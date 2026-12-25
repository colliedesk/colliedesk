// Package hcrequest is a help center's request channel: the help center's Submit a request and My
// requests pages (docs/user/help-center-requests.md). A visitor's request waits until they confirm it
// from the email sent to the address they typed; the confirmation is the one raw event the channel
// receives, and it opens a conversation with the request's subject, description and files. The pages,
// the waiting requests and their emails are the help center's (internal/helpcenter); this adapter is
// the channel the pipeline knows. It has no configuration of its own and sends nothing itself: replies
// leave by email.
package hcrequest

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/attachments"
	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// Type is the request channel's type.
const Type channels.Type = domain.ChannelHelpCenterRequest

// Tag marks every conversation a confirmed request opens.
const Tag = "help-center-request"

// Paths of the request pages below a help center's address.
const (
	FormPath     = "/requests/new"
	RequestsPath = "/requests"
)

// Config is what the type needs of the server.
type Config struct {
	// Address is the public address of help center helpCenterID of the workspace, without a trailing
	// slash, for the page links the configuration shows; nil shows none.
	Address func(ctx context.Context, tx pgx.Tx, workspaceID, helpCenterID string) (string, error)
}

// Adapter is the request channel type.
type Adapter struct{ config Config }

// New returns the request channel type.
func New(config Config) *Adapter { return &Adapter{config: config} }

func (a *Adapter) Definition() channels.Definition {
	return channels.Definition{Type: Type, Name: "Help center requests", Guide: "help-center-requests.md", Capabilities: []string{"form", "attachments_in"},
		// A confirmation names its request: confirming twice stores it once.
		Identified: true,
		ReplyTo:    channels.IdentityEmail, RepliesVia: domain.ChannelEmail,
		// A form that is off, unknown or locked answers as a page the help center does not have.
		WhenOff: channels.OffRefuse,
		// No rate limit of its own: every request was bounded when it was sent (the form's limits and the
		// email caps), and a request the visitor proved is never refused at the last step.
		Defaults: channels.Settings{JoinPolicy: channels.JoinPolicy{Kind: channels.JoinNever}, DefaultTags: []string{Tag}}}
}

func (a *Adapter) Config() channels.ConfigPart     { return config{address: a.config.Address} }
func (a *Adapter) Inbound() channels.InboundPart   { return inbound{} }
func (a *Adapter) Outbound() channels.OutboundPart { return nil }

// Public is the request channel's configuration as the API shows it.
type Public struct {
	HelpCenterID string `json:"help_center_id"`
	FormURL      string `json:"form_url"`
	RequestsURL  string `json:"requests_url"`
}

type config struct {
	address func(ctx context.Context, tx pgx.Tx, workspaceID, helpCenterID string) (string, error)
}

// Validate takes nothing: the channel has no setting of its own beyond the frame's.
func (config) Validate(_ context.Context, _ pgx.Tx, _ string, _ *channels.Channel, patch json.RawMessage) (channels.ConfigChange, error) {
	if trimmed := strings.TrimSpace(string(patch)); trimmed != "" && trimmed != "{}" && trimmed != "null" {
		return channels.ConfigChange{}, &channels.FieldError{Fields: map[string]string{"config": "A help center's request channel has nothing to configure."},
			Message: "A help center's request channel has nothing to configure: change its rules with settings, or turn it on or off."}
	}
	return channels.ConfigChange{}, nil
}

func (config) Save(context.Context, pgx.Tx, channels.Channel, channels.ConfigChange) (channels.Event, error) {
	return channels.Event{Kind: "config_changed"}, nil
}

func (c config) Public(ctx context.Context, tx pgx.Tx, channel channels.Channel) (any, error) {
	public := Public{HelpCenterID: channel.HelpCenterID}
	if c.address != nil && channel.HelpCenterID != "" {
		address, err := c.address(ctx, tx, channel.WorkspaceID, channel.HelpCenterID)
		if err != nil {
			return nil, err
		}
		if address != "" {
			public.FormURL, public.RequestsURL = address+FormPath, address+RequestsPath
		}
	}
	return public, nil
}

func (c config) Summary(ctx context.Context, tx pgx.Tx, channel channels.Channel) (string, error) {
	public, err := c.Public(ctx, tx, channel)
	if err != nil {
		return "", err
	}
	return public.(Public).FormURL, nil
}

func (config) Credentials() []channels.CredentialSpec { return nil }

func (config) Status(context.Context, pgx.Tx, channels.Channel) (channels.Status, error) {
	return channels.Status{State: channels.StateWorking}, nil
}

// Remove keeps the waiting requests: none can be confirmed while the channel is gone, and the sweep
// deletes each with its files when it expires.
func (config) Remove(context.Context, pgx.Tx, channels.Channel) error { return nil }

func (config) Snapshot(context.Context, pgx.Tx, channels.Channel) (any, error) { return nil, nil }

// Confirmed is a request its visitor confirmed: the one raw event of the channel. Only the help
// center's confirmation writes it, from a waiting request it read as the app role.
type Confirmed struct {
	RequestID   string    `json:"request_id"`
	Email       string    `json:"email"`
	Subject     string    `json:"subject"`
	Description string    `json:"description"`
	SubmittedAt time.Time `json:"submitted_at"`
	Files       []File    `json:"files,omitempty"`
}

// File is a file of a confirmed request, already in storage.
type File struct {
	Name        string `json:"name"`
	ContentType string `json:"content_type"`
	Key         string `json:"key"`
	Size        int64  `json:"size"`
	SHA256      string `json:"sha256"`
}

type inbound struct{}

func (inbound) Mode() channels.IngestMode { return channels.Sync }

// Parse makes the request's message. The visitor proved the address by opening the email sent to it,
// so the mark is authentication pass, which a trial may reply to; the time they sent the form stays on
// the message (submitted_at), dated itself when they confirmed.
func (inbound) Parse(_ context.Context, _ channels.Channel, _ any, raw channels.Raw) ([]channels.Inbound, error) {
	var request Confirmed
	if err := json.Unmarshal(raw.JSON, &request); err != nil {
		return nil, fmt.Errorf("read confirmed request: %w", err)
	}
	address := strings.ToLower(strings.TrimSpace(request.Email))
	if address == "" || request.RequestID == "" {
		return nil, fmt.Errorf("read confirmed request: no address or request")
	}
	sentAt := raw.ReceivedAt
	if sentAt.IsZero() {
		sentAt = time.Now().UTC()
	}
	submitted := request.SubmittedAt.UTC()
	files := make([]channels.InboundFile, 0, len(request.Files))
	names := make([]domain.EmailAttachment, 0, len(request.Files))
	for _, file := range request.Files {
		files = append(files, channels.InboundFile{Name: file.Name, ContentType: file.ContentType,
			Object: &attachments.Object{Key: file.Key, Size: file.Size, SHA256: file.SHA256}})
		names = append(names, domain.EmailAttachment{Filename: file.Name, ContentType: file.ContentType})
	}
	return []channels.Inbound{{
		ExternalID: "request:" + request.RequestID,
		Sender:     channels.Sender{Identity: channels.Identity{Kind: channels.IdentityEmail, Value: address}, Email: address},
		Subject:    request.Subject, Text: request.Description, Files: files, SentAt: sentAt,
		EmailMeta: &domain.IncomingEmail{From: address, Authentication: "pass", Via: domain.ViaHelpCenter, SubmittedAt: &submitted, Attachments: names},
	}}, nil
}
