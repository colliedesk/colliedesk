package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/attachments"
	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// Requests sent from a help center's Submit a request form (#290, docs/internals/help-center.md
// "Requests"). The public site writes the waiting request, its files and the sign-in links and sessions
// of My requests as the reader of the help center it serves; opening the conversation, reading what My
// requests shows and the email queue run as the app role, and only the counts that cross workspaces (an
// address's emails on the whole server) in a privileged transaction.

// Limits of the request form and of its emails.
const (
	// HelpCenterRequestKeptFor is how long a request waits for its confirmation before it is deleted.
	HelpCenterRequestKeptFor = 7 * 24 * time.Hour
	// HelpCenterRequestLinkFor is how long a sign-in link of My requests works, once.
	HelpCenterRequestLinkFor = 30 * time.Minute
	// HelpCenterRequestSessionFor is how long a signed-in My requests lasts.
	HelpCenterRequestSessionFor = 7 * 24 * time.Hour
	// HelpCenterRequestSameFor: the same address, subject and description sent again within it is the
	// request already waiting (a second press of Send), with no second email.
	HelpCenterRequestSameFor = 10 * time.Minute
	// MaxHelpCenterRequestsWaiting is how many requests one address may have waiting at once.
	MaxHelpCenterRequestsWaiting = 5
	// MaxHelpCenterRequestFiles is how many files a request may carry.
	MaxHelpCenterRequestFiles = 5
	// MaxHelpCenterRequestSubject and MaxHelpCenterRequestDescription bound the text, in characters.
	MaxHelpCenterRequestSubject     = 200
	MaxHelpCenterRequestDescription = 20000
	// MaxHelpCenterPendingBytes bounds the files of a workspace's waiting requests, which its storage
	// does not count until they are confirmed.
	MaxHelpCenterPendingBytes = 200 << 20
	// Emails (confirmations and sign-in links) a workspace sends a day, on its trial and once paid or
	// self-hosted; and what one address receives from every workspace of the server, an hour and a day.
	HelpCenterRequestEmailsTrial   = 50
	HelpCenterRequestEmailsPaid    = 500
	HelpCenterRequestEmailsPerHour = 3
	HelpCenterRequestEmailsPerDay  = 10
	// HelpCenterPendingShown is how many waiting requests the team's list shows.
	HelpCenterPendingShown = 50
)

var (
	// ErrHelpCenterRequestsWaiting refuses a request from an address that has
	// MaxHelpCenterRequestsWaiting waiting already.
	ErrHelpCenterRequestsWaiting = errors.New("this address has too many requests waiting for their confirmation")
	// ErrHelpCenterRequestEmailCap refuses a request or a sign-in whose email the caps do not allow now.
	ErrHelpCenterRequestEmailCap = errors.New("no more emails can be sent to this address now")
	// ErrHelpCenterPendingFull refuses a request whose files would pass MaxHelpCenterPendingBytes.
	ErrHelpCenterPendingFull = errors.New("the help center holds too many files waiting for confirmation")
)

// HelpCenterRequestToken makes a token for a link or a session and the SHA-256 the database keeps.
func HelpCenterRequestToken() (token string, hash []byte, err error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, err
	}
	token = base64.RawURLEncoding.EncodeToString(raw)
	return token, HelpCenterRequestTokenHash(token), nil
}

// HelpCenterRequestTokenHash is the SHA-256 the database keeps of a token.
func HelpCenterRequestTokenHash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// HelpCenterRequestPage is where a request or a sign-in was asked for: the language and address of the
// help center's pages, and its title, for the email's words and link.
type HelpCenterRequestPage struct {
	Locale, Address, Title string
	// ReturnPath is where a sign-in link leads once used, below the help center's root: the page it was
	// asked from (an article kept for signed-in customers). Empty leads to My requests. Only a sign-in
	// link keeps it.
	ReturnPath string
}

// NewHelpCenterRequest is a request a visitor sent, its files already in storage.
type NewHelpCenterRequest struct {
	ChannelID                   string
	Email, Subject, Description string
	Page                        HelpCenterRequestPage
	Files                       []HelpCenterRequestFile
}

// HelpCenterRequestFile is a file of a waiting request.
type HelpCenterRequestFile struct {
	Name, ContentType string
	Object            attachments.Object
}

// HelpCenterRequestDedupe is the hash a request is recognised by when it is sent twice.
func HelpCenterRequestDedupe(email, subject, description string) []byte {
	sum := sha256.Sum256([]byte(strings.ToLower(email) + "\x00" + subject + "\x00" + description))
	return sum[:]
}

// SubmitHelpCenterRequest keeps a visitor's request waiting for its confirmation, as the reader of help
// center helpCenterID. The same request sent again within HelpCenterRequestSameFor is the one already
// waiting (duplicate true): nothing is added and no email goes again. An address with
// MaxHelpCenterRequestsWaiting waiting is refused with ErrHelpCenterRequestsWaiting.
func (s *Store) SubmitHelpCenterRequest(ctx context.Context, workspaceID, helpCenterID string, in NewHelpCenterRequest) (duplicate bool, err error) {
	keys := make([]string, len(in.Files))
	for i, file := range in.Files {
		keys[i] = file.Object.Key
	}
	email := strings.ToLower(in.Email)
	dedupe := HelpCenterRequestDedupe(email, in.Subject, in.Description)
	return helpCenterScoped(ctx, s, workspaceID, helpCenterID, func(tx pgx.Tx, helpCenterID string) (bool, error) {
		// Two presses of Send at once wait for each other here, so the second sees the first.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('help_center_request:'||$1::text||':'||$2::text,0))`, workspaceID, email); err != nil {
			return false, fmt.Errorf("lock the address's requests: %w", err)
		}
		var same bool
		var waiting int
		if err := tx.QueryRow(ctx, `SELECT
				EXISTS (SELECT 1 FROM help_center_requests WHERE workspace_id=$1 AND help_center_id=$2 AND email=$3 AND dedupe_hash=$4
					AND confirmed_at IS NULL AND created_at > now() - make_interval(secs => $5)),
				(SELECT count(*) FROM help_center_requests WHERE workspace_id=$1 AND help_center_id=$2 AND email=$3
					AND confirmed_at IS NULL AND expires_at > now())`,
			workspaceID, helpCenterID, email, dedupe, HelpCenterRequestSameFor.Seconds()).Scan(&same, &waiting); err != nil {
			return false, fmt.Errorf("find the address's waiting requests: %w", err)
		}
		if same {
			return true, nil
		}
		if waiting >= MaxHelpCenterRequestsWaiting {
			return false, ErrHelpCenterRequestsWaiting
		}
		// A file's bytes may back another row too: the lock keeps a cleanup from removing them before
		// this row points at them.
		if err := VerifyObjects(ctx, tx, s.objects, keys...); err != nil {
			return false, err
		}
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO help_center_requests(workspace_id,help_center_id,channel_id,email,subject,description,dedupe_hash,
				locale,page_address,site_title,expires_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,now() + make_interval(secs => $11)) RETURNING id::text`,
			workspaceID, helpCenterID, in.ChannelID, email, in.Subject, in.Description, dedupe, in.Page.Locale, in.Page.Address,
			cutTitle(in.Page.Title), HelpCenterRequestKeptFor.Seconds()).Scan(&id); err != nil {
			return false, fmt.Errorf("keep the request: %w", err)
		}
		for position, file := range in.Files {
			if _, err := tx.Exec(ctx, `INSERT INTO help_center_request_files(workspace_id,request_id,position,filename,content_type,size,sha256,storage_key)
				VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, workspaceID, id, position, file.Name, file.ContentType, file.Object.Size, file.Object.SHA256, file.Object.Key); err != nil {
				return false, fmt.Errorf("keep the request's file: %w", err)
			}
		}
		return false, nil
	})
}

// cutTitle bounds a help center's title as the request tables keep it.
func cutTitle(title string) string {
	if runes := []rune(title); len(runes) > 200 {
		return string(runes[:200])
	}
	return title
}

// HelpCenterRequestRoom says whether one more email of help center requests may go to address from the
// workspace now: under the workspace's daily cap (perDay, by its plan) and under the address's caps on
// the whole server. It also says whether files of size more bytes fit among the workspace's waiting
// requests. Only the counts leave the transaction: the rows of other workspaces never do.
func (s *Store) HelpCenterRequestRoom(ctx context.Context, workspaceID, address string, perDay int, size int64) error {
	var workspaceSent, addressHour, addressDay int
	var pending int64
	err := s.db.Privileged(ctx, database.PrivilegeHelpCenterRequestEmails, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM help_center_requests WHERE workspace_id=$1 AND created_at > now() - interval '1 day')
				+ (SELECT count(*) FROM help_center_request_sessions WHERE workspace_id=$1 AND kind='link' AND created_at > now() - interval '1 day'),
			(SELECT count(*) FROM help_center_requests WHERE email=$2 AND created_at > now() - interval '1 hour')
				+ (SELECT count(*) FROM help_center_request_sessions WHERE email=$2 AND kind='link' AND created_at > now() - interval '1 hour'),
			(SELECT count(*) FROM help_center_requests WHERE email=$2 AND created_at > now() - interval '1 day')
				+ (SELECT count(*) FROM help_center_request_sessions WHERE email=$2 AND kind='link' AND created_at > now() - interval '1 day'),
			(SELECT COALESCE(sum(f.size),0) FROM help_center_request_files f JOIN help_center_requests r ON r.workspace_id=f.workspace_id AND r.id=f.request_id
				WHERE f.workspace_id=$1 AND r.confirmed_at IS NULL)`,
			workspaceID, strings.ToLower(address)).Scan(&workspaceSent, &addressHour, &addressDay, &pending)
	}, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return fmt.Errorf("count help center request emails: %w", err)
	}
	if workspaceSent >= perDay || addressHour >= HelpCenterRequestEmailsPerHour || addressDay >= HelpCenterRequestEmailsPerDay {
		return ErrHelpCenterRequestEmailCap
	}
	if size > 0 && pending+size > MaxHelpCenterPendingBytes {
		return ErrHelpCenterPendingFull
	}
	return nil
}

// HelpCenterRequestToConfirm is what the confirmation page shows of a link.
type HelpCenterRequestToConfirm struct {
	// State is "waiting" (it can be confirmed), "confirmed" (it was: ConversationID), "expired", or ""
	// for a link that names no request of the help center.
	State          string
	Email, Subject string
	ConversationID string
	// CreatedAt is when it was sent; Files how many files it carries.
	CreatedAt time.Time
	Files     int
}

// HelpCenterRequestByToken reads the request a confirmation link names on help center helpCenterID,
// without confirming it (a mail scanner that opens the link changes nothing). It reads as the app role:
// the reader never reads a request's text back.
func (s *Store) HelpCenterRequestByToken(ctx context.Context, workspaceID, helpCenterID, token string) (HelpCenterRequestToConfirm, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (HelpCenterRequestToConfirm, error) {
		var found HelpCenterRequestToConfirm
		var subject, conversation *string
		var confirmed, expired bool
		err := tx.QueryRow(ctx, `SELECT r.email,r.subject,r.conversation_id::text,r.confirmed_at IS NOT NULL,r.expires_at <= now(),r.created_at,
				(SELECT count(*) FROM help_center_request_files f WHERE f.workspace_id=r.workspace_id AND f.request_id=r.id)
			FROM help_center_requests r WHERE r.workspace_id=$1 AND r.help_center_id=$2 AND r.token_hash=$3`, workspaceID, helpCenterID, HelpCenterRequestTokenHash(token)).
			Scan(&found.Email, &subject, &conversation, &confirmed, &expired, &found.CreatedAt, &found.Files)
		if errors.Is(err, pgx.ErrNoRows) {
			return HelpCenterRequestToConfirm{}, nil
		}
		if err != nil {
			return HelpCenterRequestToConfirm{}, fmt.Errorf("read the request to confirm: %w", err)
		}
		switch {
		case confirmed:
			found.State = "confirmed"
		case expired:
			found.State = "expired"
		default:
			found.State = "waiting"
		}
		if subject != nil {
			found.Subject = *subject
		}
		if conversation != nil {
			found.ConversationID = *conversation
		}
		return found, nil
	})
}

// ConfirmedHelpCenterRequest is a confirmation's outcome.
type ConfirmedHelpCenterRequest struct {
	// State is "confirmed" (now), "already" (before: Email is empty, nothing to sign in as), "expired",
	// "off" (the help center takes no requests now:
	// the request keeps waiting), or "" for a link that names no request of the help center.
	State          string
	Email          string
	ConversationID string
	// Number is the conversation's number, for the address of the request in My requests.
	Number int64
}

// ConfirmHelpCenterRequest opens the conversation of the waiting request a confirmation link names, on
// help center helpCenterID: receive runs the request through its channel's pipeline (the one writer of
// conversations from a channel) and returns the conversation it opened or found. The request then keeps
// no text of its own (it is in the conversation) and only names the conversation, so a second
// confirmation opens it again and nothing else. No transaction is held while the pipeline writes (it
// takes a connection of its own): the pipeline stores a request's message once, by the request's id, so
// two confirmations at once still open one conversation, and the second finds it.
func (s *Store) ConfirmHelpCenterRequest(ctx context.Context, workspaceID, helpCenterID, token string,
	receive func(ctx context.Context, channel channels.Channel, request HelpCenterRequestConfirmation) (string, error)) (ConfirmedHelpCenterRequest, error) {
	type waiting struct {
		result  ConfirmedHelpCenterRequest
		request HelpCenterRequestConfirmation
		channel channels.Channel
	}
	read, err := scoped(ctx, s, workspaceID, func(tx pgx.Tx) (waiting, error) {
		var found waiting
		var subject, description, conversation *string
		var confirmed, expired bool
		var channelID string
		err := tx.QueryRow(ctx, `SELECT r.id::text,r.channel_id::text,r.email,r.subject,r.description,r.created_at,r.conversation_id::text,
				r.confirmed_at IS NOT NULL,r.expires_at <= now(),COALESCE(c.number,0)
			FROM help_center_requests r LEFT JOIN conversations c ON c.workspace_id=r.workspace_id AND c.id=r.conversation_id
			WHERE r.workspace_id=$1 AND r.help_center_id=$2 AND r.token_hash=$3`,
			workspaceID, helpCenterID, HelpCenterRequestTokenHash(token)).
			Scan(&found.request.ID, &channelID, &found.request.Email, &subject, &description, &found.request.SubmittedAt, &conversation, &confirmed, &expired, &found.result.Number)
		if errors.Is(err, pgx.ErrNoRows) {
			return waiting{}, nil
		}
		if err != nil {
			return waiting{}, fmt.Errorf("read the request to confirm: %w", err)
		}
		found.result.Email = found.request.Email
		switch {
		// Confirmed before: the link proves nothing now (an old email may be forwarded or shared), so it
		// opens no session; the page says it is confirmed and leads to the sign-in.
		case confirmed:
			found.result.State, found.result.ConversationID, found.result.Email = "already", deref(conversation), ""
			return found, nil
		case expired:
			found.result.State = "expired"
			return found, nil
		}
		channel, err := s.channelByID(ctx, tx, workspaceID, channelID)
		if err != nil && !errors.Is(err, channels.ErrNotFound) {
			return waiting{}, err
		}
		if err != nil || !channel.Live() || !channel.Enabled {
			found.result.State = "off"
			return found, nil
		}
		found.channel = channel
		found.request.Subject, found.request.Description = deref(subject), deref(description)
		rows, err := tx.Query(ctx, `SELECT filename,content_type,size,sha256,storage_key FROM help_center_request_files WHERE workspace_id=$1 AND request_id=$2 ORDER BY position`,
			workspaceID, found.request.ID)
		if err != nil {
			return waiting{}, fmt.Errorf("read the request's files: %w", err)
		}
		found.request.Files, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (HelpCenterRequestFile, error) {
			var file HelpCenterRequestFile
			err := row.Scan(&file.Name, &file.ContentType, &file.Object.Size, &file.Object.SHA256, &file.Object.Key)
			return file, err
		})
		if err != nil {
			return waiting{}, fmt.Errorf("read the request's files: %w", err)
		}
		return found, nil
	})
	if err != nil || read.result.State != "" || read.request.ID == "" {
		return read.result, err
	}
	conversationID, err := receive(ctx, read.channel, read.request)
	if err != nil {
		// A confirmation at the same moment may have stored the message first: the request's id finds it.
		if conversationID, err = receive(ctx, read.channel, read.request); err != nil {
			return ConfirmedHelpCenterRequest{}, err
		}
	}
	result := read.result
	result.State, result.ConversationID = "confirmed", conversationID
	_, err = scoped(ctx, s, workspaceID, func(tx pgx.Tx) (struct{}, error) {
		if _, err := tx.Exec(ctx, `DELETE FROM help_center_request_files WHERE workspace_id=$1 AND request_id=$2`, workspaceID, read.request.ID); err != nil {
			return struct{}{}, fmt.Errorf("drop the request's files: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE help_center_requests SET confirmed_at=COALESCE(confirmed_at,now()),conversation_id=NULLIF($3,'')::uuid,subject=NULL,description=NULL
			WHERE workspace_id=$1 AND id=$2`, workspaceID, read.request.ID, conversationID); err != nil {
			return struct{}{}, fmt.Errorf("mark the request confirmed: %w", err)
		}
		if conversationID == "" {
			return struct{}{}, nil
		}
		return struct{}{}, tx.QueryRow(ctx, `SELECT COALESCE(number,0) FROM conversations WHERE workspace_id=$1 AND id=$2`, workspaceID, conversationID).Scan(&result.Number)
	})
	if err != nil {
		return ConfirmedHelpCenterRequest{}, fmt.Errorf("finish the confirmation: %w", err)
	}
	return result, nil
}

// HelpCenterRequestConfirmation is a waiting request as its confirmation hands it to the pipeline.
type HelpCenterRequestConfirmation struct {
	ID, Email, Subject, Description string
	SubmittedAt                     time.Time
	Files                           []HelpCenterRequestFile
}

// StartHelpCenterRequestSignIn queues a one-time sign-in link of My requests for address, as the reader
// of help center helpCenterID; the email sender makes its token right before it goes.
func (s *Store) StartHelpCenterRequestSignIn(ctx context.Context, workspaceID, helpCenterID, address string, page HelpCenterRequestPage) error {
	_, err := helpCenterScoped(ctx, s, workspaceID, helpCenterID, func(tx pgx.Tx, helpCenterID string) (struct{}, error) {
		_, err := tx.Exec(ctx, `INSERT INTO help_center_request_sessions(workspace_id,help_center_id,email,kind,locale,page_address,site_title,expires_at,mail_status,return_path)
			VALUES($1,$2,$3,'link',$4,$5,$6,now() + make_interval(secs => $7),'queued',NULLIF($8,''))`,
			workspaceID, helpCenterID, strings.ToLower(address), page.Locale, page.Address, cutTitle(page.Title), HelpCenterRequestLinkFor.Seconds(), page.ReturnPath)
		if err != nil {
			return struct{}{}, fmt.Errorf("queue the sign-in link: %w", err)
		}
		return struct{}{}, nil
	})
	return err
}

// HelpCenterRequestLinkState says what a sign-in link of help center helpCenterID is now: "valid",
// "used", "expired", or "" for a token that is no link of it, with the address it signs in. It changes
// nothing.
func (s *Store) HelpCenterRequestLinkState(ctx context.Context, workspaceID, helpCenterID, token string) (state, address string, err error) {
	type link struct{ state, address string }
	found, err := helpCenterScoped(ctx, s, workspaceID, helpCenterID, func(tx pgx.Tx, helpCenterID string) (link, error) {
		var used, expired bool
		var email string
		err := tx.QueryRow(ctx, `SELECT email,used_at IS NOT NULL,expires_at <= now() FROM help_center_request_sessions
			WHERE workspace_id=$1 AND help_center_id=$2 AND kind='link' AND token_hash=$3`, workspaceID, helpCenterID, HelpCenterRequestTokenHash(token)).Scan(&email, &used, &expired)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return link{}, nil
		case err != nil:
			return link{}, fmt.Errorf("read the sign-in link: %w", err)
		case used:
			return link{"used", email}, nil
		case expired:
			return link{"expired", email}, nil
		}
		return link{"valid", email}, nil
	})
	return found.state, found.address, err
}

// HelpCenterRequestChannel is the live, on request channel of help center helpCenterID, "" when it takes
// no requests now.
func (s *Store) HelpCenterRequestChannel(ctx context.Context, workspaceID, helpCenterID string) (string, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (string, error) {
		id, enabled, found, err := helpCenterRequestChannel(ctx, tx, workspaceID, helpCenterID, false)
		if err != nil || !found || !enabled {
			return "", err
		}
		return id, nil
	})
}

// UseHelpCenterRequestLink spends a sign-in link of help center helpCenterID, once, and opens a session
// of My requests for its address: the session's token, to keep in the visitor's cookie, and the path
// below the help center's root the link was asked from ("" for none). ok is false for a link that is
// used, expired or no link of the help center.
func (s *Store) UseHelpCenterRequestLink(ctx context.Context, workspaceID, helpCenterID, token string) (session, returnPath string, ok bool, err error) {
	type opened struct {
		session, returnPath string
		ok                  bool
	}
	result, err := helpCenterScoped(ctx, s, workspaceID, helpCenterID, func(tx pgx.Tx, helpCenterID string) (opened, error) {
		var email, locale, address, title, returnPath string
		err := tx.QueryRow(ctx, `UPDATE help_center_request_sessions SET used_at=now()
			WHERE workspace_id=$1 AND help_center_id=$2 AND kind='link' AND token_hash=$3 AND used_at IS NULL AND expires_at > now()
			RETURNING email,locale,page_address,site_title,COALESCE(return_path,'')`, workspaceID, helpCenterID, HelpCenterRequestTokenHash(token)).
			Scan(&email, &locale, &address, &title, &returnPath)
		if errors.Is(err, pgx.ErrNoRows) {
			return opened{}, nil
		}
		if err != nil {
			return opened{}, fmt.Errorf("use the sign-in link: %w", err)
		}
		session, err := openHelpCenterRequestSession(ctx, tx, workspaceID, helpCenterID, email, HelpCenterRequestPage{Locale: locale, Address: address, Title: title})
		return opened{session: session, returnPath: returnPath, ok: err == nil}, err
	})
	return result.session, result.returnPath, result.ok, err
}

// OpenHelpCenterRequestSession opens a session of My requests for an address the visitor just proved
// (a confirmed request), as the reader of help center helpCenterID, and returns its token.
func (s *Store) OpenHelpCenterRequestSession(ctx context.Context, workspaceID, helpCenterID, address string, page HelpCenterRequestPage) (string, error) {
	return helpCenterScoped(ctx, s, workspaceID, helpCenterID, func(tx pgx.Tx, helpCenterID string) (string, error) {
		return openHelpCenterRequestSession(ctx, tx, workspaceID, helpCenterID, address, page)
	})
}

func openHelpCenterRequestSession(ctx context.Context, tx pgx.Tx, workspaceID, helpCenterID, address string, page HelpCenterRequestPage) (string, error) {
	token, hash, err := HelpCenterRequestToken()
	if err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO help_center_request_sessions(workspace_id,help_center_id,email,kind,token_hash,locale,page_address,site_title,expires_at)
		VALUES($1,$2,$3,'session',$4,$5,$6,$7,now() + make_interval(secs => $8))`,
		workspaceID, helpCenterID, strings.ToLower(address), hash, page.Locale, page.Address, cutTitle(page.Title), HelpCenterRequestSessionFor.Seconds()); err != nil {
		return "", fmt.Errorf("open the session: %w", err)
	}
	return token, nil
}

// HelpCenterRequestSession is the address a session of My requests on help center helpCenterID is
// signed in as; found is false for a token that is no live session of that help center.
func (s *Store) HelpCenterRequestSession(ctx context.Context, workspaceID, helpCenterID, token string) (address string, found bool, err error) {
	address, err = helpCenterScoped(ctx, s, workspaceID, helpCenterID, func(tx pgx.Tx, helpCenterID string) (string, error) {
		var email string
		err := tx.QueryRow(ctx, `SELECT email FROM help_center_request_sessions
			WHERE workspace_id=$1 AND help_center_id=$2 AND kind='session' AND token_hash=$3 AND expires_at > now()`,
			workspaceID, helpCenterID, HelpCenterRequestTokenHash(token)).Scan(&email)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil
		}
		return email, err
	})
	if err != nil {
		return "", false, fmt.Errorf("read the session: %w", err)
	}
	return address, address != "", nil
}

// HelpCenterSignedInVisitor reports whether token is a live session of My requests on help center
// helpCenterID of the workspace whose address is still a customer's: the email of a contact of the
// workspace that was not merged into another. Such a visitor reads the articles kept for signed-in
// customers (database.WithSignedInVisitor). It reads the contacts, which the help center reader cannot,
// in the same statement as the session; the caller also checks that the help center takes requests.
func (s *Store) HelpCenterSignedInVisitor(ctx context.Context, workspaceID, helpCenterID, token string) (bool, error) {
	if !savedReplyID.MatchString(helpCenterID) {
		return false, nil
	}
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (bool, error) {
		var found bool
		err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM help_center_request_sessions r
			WHERE r.workspace_id=$1 AND r.help_center_id=$2 AND r.kind='session' AND r.token_hash=$3 AND r.expires_at > now()
			AND EXISTS (SELECT 1 FROM contacts k WHERE k.workspace_id=r.workspace_id AND k.email=r.email AND k.merged_into_id IS NULL))`,
			workspaceID, helpCenterID, HelpCenterRequestTokenHash(token)).Scan(&found)
		if err != nil {
			return false, fmt.Errorf("read the signed-in visitor: %w", err)
		}
		return found, nil
	})
}

// EndHelpCenterRequestSession signs a session of My requests out: its row goes.
func (s *Store) EndHelpCenterRequestSession(ctx context.Context, workspaceID, helpCenterID, token string) error {
	_, err := helpCenterScoped(ctx, s, workspaceID, helpCenterID, func(tx pgx.Tx, helpCenterID string) (struct{}, error) {
		_, err := tx.Exec(ctx, `DELETE FROM help_center_request_sessions WHERE workspace_id=$1 AND help_center_id=$2 AND kind='session' AND token_hash=$3`,
			workspaceID, helpCenterID, HelpCenterRequestTokenHash(token))
		return struct{}{}, err
	})
	if err != nil {
		return fmt.Errorf("end the session: %w", err)
	}
	return nil
}

// HelpCenterPendingRequests lists the requests of help center helpCenterID ("" the primary) that wait for
// their confirmation, newest first: how many, and the newest HelpCenterPendingShown.
func (s *Store) HelpCenterPendingRequests(ctx context.Context, workspaceID, helpCenterID string) (domain.HelpCenterPendingRequests, error) {
	return scoped(ctx, s, workspaceID, func(tx pgx.Tx) (domain.HelpCenterPendingRequests, error) {
		return helpCenterPendingRequests(ctx, tx, workspaceID, helpCenterID, HelpCenterPendingShown)
	})
}

func helpCenterPendingRequests(ctx context.Context, tx pgx.Tx, workspaceID, helpCenterID string, limit int) (domain.HelpCenterPendingRequests, error) {
	list := domain.HelpCenterPendingRequests{Requests: []domain.HelpCenterPendingRequest{}}
	target, err := resolveHelpCenter(ctx, tx, workspaceID, helpCenterID, false)
	if err != nil {
		return list, err
	}
	if target == "" {
		return list, nil
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM help_center_requests WHERE workspace_id=$1 AND help_center_id=$2 AND confirmed_at IS NULL AND expires_at > now()`,
		workspaceID, target).Scan(&list.Count); err != nil {
		return list, fmt.Errorf("count waiting requests: %w", err)
	}
	rows, err := tx.Query(ctx, `SELECT r.id::text,r.email,r.subject,r.created_at,r.expires_at,
			(SELECT count(*) FROM help_center_request_files f WHERE f.workspace_id=r.workspace_id AND f.request_id=r.id)
		FROM help_center_requests r WHERE r.workspace_id=$1 AND r.help_center_id=$2 AND r.confirmed_at IS NULL AND r.expires_at > now()
		ORDER BY r.created_at DESC, r.id LIMIT $3`, workspaceID, target, limit)
	if err != nil {
		return list, fmt.Errorf("list waiting requests: %w", err)
	}
	list.Requests, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.HelpCenterPendingRequest, error) {
		var item domain.HelpCenterPendingRequest
		err := row.Scan(&item.ID, &item.Email, &item.Subject, &item.CreatedAt, &item.ExpiresAt, &item.FileCount)
		item.CreatedAt, item.ExpiresAt = item.CreatedAt.UTC(), item.ExpiresAt.UTC()
		return item, err
	})
	if err != nil {
		return list, fmt.Errorf("list waiting requests: %w", err)
	}
	return list, nil
}

// SweepHelpCenterRequests deletes, in every workspace, the requests not confirmed in time with their
// files, the sessions that ended, and the sign-in links past the day the email caps count them. A file's
// bytes go unless another row still uses them. It returns how many requests it deleted.
func (s *Store) SweepHelpCenterRequests(ctx context.Context) (int, error) {
	type removed struct{ workspaceID, key string }
	var gone []removed
	var requests int
	err := s.db.Privileged(ctx, database.PrivilegeHelpCenterRequestSweep, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `WITH expired AS (
				DELETE FROM help_center_requests WHERE confirmed_at IS NULL AND expires_at <= now() RETURNING workspace_id, id)
			SELECT e.id::text, f.workspace_id::text, f.storage_key FROM expired e
			LEFT JOIN help_center_request_files f ON f.workspace_id=e.workspace_id AND f.request_id=e.id`)
		if err != nil {
			return fmt.Errorf("sweep expired requests: %w", err)
		}
		seen := map[string]bool{}
		for rows.Next() {
			var id string
			var workspaceID, key *string
			if err := rows.Scan(&id, &workspaceID, &key); err != nil {
				rows.Close()
				return err
			}
			if !seen[id] {
				seen[id] = true
				requests++
			}
			if key != nil {
				gone = append(gone, removed{*workspaceID, *key})
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM help_center_request_sessions
			WHERE (kind='session' AND expires_at <= now()) OR (kind='link' AND created_at <= now() - interval '1 day' AND expires_at <= now())`); err != nil {
			return fmt.Errorf("sweep ended sessions: %w", err)
		}
		return nil
	})
	if err != nil || s.objects == nil {
		return requests, err
	}
	done := map[removed]bool{}
	for _, item := range gone {
		if done[item] {
			continue
		}
		done[item] = true
		if err := s.DiscardObject(ctx, item.workspaceID, item.key); err != nil {
			return requests, fmt.Errorf("delete an expired request's file: %w", err)
		}
	}
	return requests, nil
}
