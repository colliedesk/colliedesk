package hcrequest_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/attachments"
	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/channels/channeltest"
	"github.com/colliedesk/colliedesk/server/internal/channels/hcrequest"
	"github.com/colliedesk/colliedesk/server/internal/channels/registry"
	"github.com/colliedesk/colliedesk/server/internal/database/databasetest"
	"github.com/colliedesk/colliedesk/server/internal/store"
)

func TestHelpCenterRequestPassesTheChannelContract(t *testing.T) {
	pool := databasetest.Pool(t)
	storage, err := attachments.NewLocalDisk(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st := store.New(pool).WithObjects(storage).WithChannels(registry.New(registry.Config{}))
	workspace := func(t *testing.T, name, adminEmail string) (string, string) {
		t.Helper()
		created, _, err := auth.New(pool, "https://desk.example.com").CreateWorkspace(context.Background(), name, adminEmail)
		if err != nil {
			t.Fatal(err)
		}
		var agentID string
		if err := pool.QueryRow(context.Background(), `SELECT id::text FROM agents WHERE workspace_id=$1`, created.ID).Scan(&agentID); err != nil {
			t.Fatal(err)
		}
		return created.ID, agentID
	}
	channeltest.Run(t, channeltest.Harness{Type: hcrequest.Type, Pool: pool, Store: st, Workspace: workspace,
		Connect: func(t *testing.T, workspaceID string, _ int) channels.Channel {
			t.Helper()
			if err := st.SetHelpCenterRequestForm(context.Background(), workspaceID, "", true, true, store.ChannelActor{}); err != nil {
				t.Fatal(err)
			}
			channel, found, err := st.DefaultChannelOfType(context.Background(), workspaceID, hcrequest.Type)
			if err != nil || !found {
				t.Fatalf("request channel: %v %v", found, err)
			}
			return channel
		},
		Raw: func(t *testing.T, channel channels.Channel, spec channeltest.Spec) channels.Raw {
			t.Helper()
			confirmed := hcrequest.Confirmed{RequestID: spec.ID, Email: spec.From + "@customer.example", Subject: "Contract request",
				Description: spec.Text, SubmittedAt: time.Now().Add(-time.Hour)}
			if spec.File != "" {
				object, err := storage.Put(context.Background(), channel.WorkspaceID, strings.NewReader(spec.File), int64(len(spec.File)))
				if err != nil {
					t.Fatal(err)
				}
				confirmed.Files = []hcrequest.File{{Name: "file.txt", ContentType: "text/plain", Key: object.Key, Size: object.Size, SHA256: object.SHA256}}
			}
			body, err := json.Marshal(confirmed)
			if err != nil {
				t.Fatal(err)
			}
			return channels.Raw{JSON: body}
		},
	})
}
