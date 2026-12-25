// Package sandbox fills a sandbox workspace with sample work to try things on, an AI agent above all:
// customers, conversations, knowledge base articles and saved replies. The dates are relative to the
// moment of seeding.
package sandbox

import (
	"archive/zip"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/attachments"
	"github.com/colliedesk/colliedesk/server/internal/bundle"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/domain"
	"github.com/colliedesk/colliedesk/server/internal/store"
	"github.com/jackc/pgx/v5"
)

//go:embed seed.json
var seedJSON []byte

const (
	// seedSource names the sample conversations in the import ledger while they are written; the ledger
	// keeps "bundle:sandbox" only until they are turned into ordinary conversations.
	seedSource = "sandbox"
	// collectionName is the knowledge base collection the sample articles are in.
	collectionName = "Support"
	// teammate writes the sample replies: no real person wrote them.
	teammate = "Jordan (sample teammate)"
)

// Service fills, resets and deletes sandboxes.
type Service struct {
	DB *database.DB
	// Storage holds the workspaces' files; nil when the server stores none.
	Storage attachments.Storage
	// Now is the clock the sample dates are relative to; nil is time.Now.
	Now func() time.Time
	// Timeout bounds one fill or reset, waiting its turn included; zero is a minute.
	Timeout time.Duration
}

type seedData struct {
	Contacts      []bundle.Contact   `json:"contacts"`
	Conversations []seedConversation `json:"conversations"`
	Articles      []struct {
		Title string `json:"title"`
		Body  string `json:"body"`
	} `json:"articles"`
	SavedReplies []struct {
		Title string `json:"title"`
		Body  string `json:"body"`
	} `json:"saved_replies"`
}

type seedConversation struct {
	ID                 string   `json:"id"`
	Contact            string   `json:"contact"`
	Subject            string   `json:"subject"`
	Status             string   `json:"status"`
	Priority           string   `json:"priority"`
	Tags               []string `json:"tags"`
	Assign             bool     `json:"assign"`
	ResolvedMinutesAgo int      `json:"resolved_minutes_ago"`
	Messages           []struct {
		Kind       string `json:"kind"`
		MinutesAgo int    `json:"minutes_ago"`
		Body       string `json:"body"`
	} `json:"messages"`
}

// errNotSandbox: the sample work is only ever written into a sandbox.
var errNotSandbox = errors.New("the workspace is not a sandbox")

// seed writes the sample work into the empty sandbox workspaceID, some of it assigned to the member with
// email, and marks the sandbox seeded. It refuses every other workspace.
func (s *Service) seed(ctx context.Context, workspaceID, email string) error {
	var data seedData
	if err := json.Unmarshal(seedJSON, &data); err != nil {
		return fmt.Errorf("read the sample data: %w", err)
	}
	var slug, agentID, channelID string
	err := s.DB.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT slug FROM workspaces WHERE id=$1 AND sandbox_of IS NOT NULL`, workspaceID).Scan(&slug)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotSandbox
		}
		if err != nil {
			return err
		}
		// Whoever asked may not be a member (an admin resetting a sandbox they never opened): the
		// longest-standing member takes their part.
		if err := tx.QueryRow(ctx, `SELECT id::text,email FROM agents WHERE workspace_id=$1 AND deactivated_at IS NULL
			ORDER BY (email=lower($2)) DESC,created_at,id LIMIT 1`, workspaceID, email).Scan(&agentID, &email); err != nil {
			return fmt.Errorf("find the member: %w", err)
		}
		channelID, err = sampleChannel(ctx, tx, workspaceID, slug)
		return err
	})
	if err != nil {
		return fmt.Errorf("seed sandbox: %w", err)
	}
	if err := s.conversations(ctx, workspaceID, slug, channelID, email, data); err != nil {
		return fmt.Errorf("seed sandbox conversations: %w", err)
	}
	if err := s.knowledge(ctx, workspaceID, store.Actor{AgentID: agentID}, data); err != nil {
		return fmt.Errorf("seed sandbox knowledge: %w", err)
	}
	return s.finish(ctx, workspaceID)
}

// sampleChannel is the sandbox's email channel: its address is under .invalid, which can never receive
// or send mail. A reset keeps it.
func sampleChannel(ctx context.Context, tx pgx.Tx, workspaceID, slug string) (string, error) {
	address := "support@" + slug + ".invalid"
	var channelID string
	err := tx.QueryRow(ctx, `SELECT channel_id::text FROM email_channels WHERE workspace_id=$1 AND support_address=$2`, workspaceID, address).Scan(&channelID)
	if !errors.Is(err, pgx.ErrNoRows) {
		return channelID, err
	}
	channelID, err = store.AddChannelRow(ctx, tx, workspaceID, domain.ChannelEmail, "Sample email", map[string]any{"source": seedSource})
	if err != nil {
		return "", fmt.Errorf("add the sample channel: %w", err)
	}
	if err := store.SaveEmailChannel(ctx, tx, workspaceID, channelID, address, nil); err != nil {
		return "", fmt.Errorf("add the sample channel: %w", err)
	}
	return channelID, nil
}

// conversations writes them as a bundle, which checks every count and writes all of them or none.
func (s *Service) conversations(ctx context.Context, workspaceID, slug, channelID, email string, data seedData) error {
	now := time.Now().UTC()
	if s.Now != nil {
		now = s.Now().UTC()
	}
	ago := func(minutes int) time.Time { return now.Add(-time.Duration(minutes) * time.Minute) }
	file := bundle.Bundle{Format: bundle.Format, Source: seedSource, Contacts: data.Contacts}
	counts := bundle.Counts{Contacts: len(data.Contacts), Conversations: len(data.Conversations)}
	for _, sample := range data.Conversations {
		conversation := bundle.Conversation{ID: sample.ID, Contact: sample.Contact, Subject: sample.Subject, Status: sample.Status,
			Priority: sample.Priority, Tags: sample.Tags, ChannelID: channelID}
		if sample.Assign {
			conversation.AssigneeEmail = email
		}
		for i, message := range sample.Messages {
			written := bundle.Message{ID: fmt.Sprintf("%s-%d", sample.ID, i+1), Kind: message.Kind, Body: message.Body, CreatedAt: ago(message.MinutesAgo)}
			switch message.Kind {
			case "incoming":
				counts.Incoming++
			case "outgoing":
				written.AuthorName = teammate
				counts.Outgoing++
			default:
				written.AuthorName = teammate
				counts.Notes++
			}
			conversation.Messages = append(conversation.Messages, written)
		}
		conversation.CreatedAt = conversation.Messages[0].CreatedAt
		conversation.UpdatedAt = conversation.Messages[len(conversation.Messages)-1].CreatedAt
		if sample.ResolvedMinutesAgo > 0 {
			conversation.StatusChanges = []bundle.StatusChange{{From: "open", To: sample.Status, At: ago(sample.ResolvedMinutesAgo)}}
			counts.StatusChanges++
		}
		file.Conversations = append(file.Conversations, conversation)
	}
	file.Counts = counts
	manifest, err := json.Marshal(file)
	if err != nil {
		return err
	}
	var zipped bytes.Buffer
	writer := zip.NewWriter(&zipped)
	entry, err := writer.Create("bundle.json")
	if err == nil {
		_, err = entry.Write(manifest)
	}
	if err == nil {
		err = writer.Close()
	}
	if err != nil {
		return err
	}
	archive, err := bundle.Read(bytes.NewReader(zipped.Bytes()), int64(zipped.Len()))
	if err != nil {
		return err
	}
	report, err := bundle.RunWithDB(ctx, s.DB, archive, bundle.Options{WorkspaceID: workspaceID, WorkspaceSlug: slug, Exclusive: true})
	if err != nil {
		return err
	}
	if report.Status != bundle.StatusOK {
		return fmt.Errorf("the sample conversations do not add up: %v", report.Problems)
	}
	return nil
}

func (s *Service) knowledge(ctx context.Context, workspaceID string, actor store.Actor, data seedData) error {
	desk := store.NewWithDB(s.DB)
	collection, err := desk.CreateKBCollection(ctx, workspaceID, actor, store.KBCollectionInput{Name: collectionName})
	if err != nil {
		return err
	}
	for _, article := range data.Articles {
		if _, err := desk.CreateKBArticle(ctx, workspaceID, actor, store.KBArticleInput{
			CollectionID: collection.ID, Title: article.Title, BodyMD: article.Body, Status: domain.KBPublished,
		}); err != nil {
			return err
		}
	}
	for _, reply := range data.SavedReplies {
		if _, err := desk.CreateSavedReply(ctx, workspaceID, actor, reply.Title, reply.Body, domain.SavedReplyActions{}); err != nil {
			return err
		}
	}
	return nil
}

// finish turns the imported rows into ordinary conversations, as if they had arrived here, and marks the
// sandbox seeded. An imported conversation says so and behaves differently (no numbers counted as the
// team's work, "Imported ticket" on the page).
func (s *Service) finish(ctx context.Context, workspaceID string) error {
	source := "bundle:" + seedSource
	return s.DB.InWorkspace(ctx, workspaceID, func(tx pgx.Tx) error {
		for _, statement := range []string{
			`UPDATE conversations SET origin=NULL WHERE workspace_id=$1 AND id IN (SELECT target_id FROM import_items WHERE workspace_id=$1 AND source=$2 AND entity='ticket')`,
			`UPDATE messages SET origin=NULL WHERE workspace_id=$1 AND id IN (SELECT target_id FROM import_items WHERE workspace_id=$1 AND source=$2 AND entity='thread')`,
			`DELETE FROM import_items WHERE workspace_id=$1 AND source=$2`,
		} {
			if _, err := tx.Exec(ctx, statement, workspaceID, source); err != nil {
				return fmt.Errorf("finish the sample conversations: %w", err)
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE workspaces SET sandbox_seeded_at=now() WHERE id=$1 AND sandbox_of IS NOT NULL`, workspaceID); err != nil {
			return fmt.Errorf("mark the sandbox seeded: %w", err)
		}
		return nil
	})
}
