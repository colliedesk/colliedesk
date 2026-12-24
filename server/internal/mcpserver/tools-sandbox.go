package mcpserver

import (
	"net/http"
	"slices"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/auth"
)

type restSandbox struct {
	Sandbox *struct {
		Name          string     `json:"name"`
		Slug          string     `json:"slug"`
		URL           string     `json:"url"`
		CreatedAt     time.Time  `json:"created_at"`
		SeededAt      *time.Time `json:"seeded_at"`
		Conversations int        `json:"conversations"`
	} `json:"sandbox"`
	InSandbox bool `json:"in_sandbox"`
	Parent    *struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	} `json:"parent"`
}

type sandboxOpenOut struct {
	InSandbox bool       `json:"in_sandbox"`
	Created   bool       `json:"created"`
	Sandbox   any        `json:"sandbox"`
	Link      string     `json:"link,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	Next      string     `json:"next"`
}

const (
	sandboxNextStep = "Give the person the link. To connect an AI agent to the sandbox, they create a token there (Settings → AI & agents) and add it as a server " +
		"named colliedesk-sandbox: use that token, not the browser sign-in (OAuth), which can connect the real workspace. Nothing sent in the sandbox reaches anyone."
	noSandboxYet   = "This workspace has no sandbox yet, and making one needs workspace:update. Ask an admin to make it in Settings → AI & agents."
	noSandboxReset = "This workspace has no sandbox. colliedesk_sandbox_open makes one."
)

func sandboxOpen(c *call, _ map[string]any) (any, error) {
	var status restSandbox
	if err := c.refuse(c.get("/api/v1/sandbox", nil, &status), c.notFound); err != nil {
		return nil, err
	}
	out := sandboxOpenOut{InSandbox: status.InSandbox, Sandbox: status.Sandbox}
	if status.InSandbox {
		out.Next = "You are in a sandbox already: what you send here reaches nobody."
		if status.Parent != nil {
			out.Next += " The person opens " + status.Parent.Name + " at " + status.Parent.URL + "."
		}
		return out, nil
	}
	if status.Sandbox == nil {
		me, err := c.me()
		if err != nil {
			return nil, err
		}
		if !slices.Contains(me.Permissions, auth.PermWorkspaceUpdate) {
			return nil, &toolError{noSandboxYet}
		}
		err = c.rest.do(c.ctx, c.token, http.MethodPut, "/api/v1/sandbox", nil, nil, &status)
		if err := c.refuse(err, c.notFound); err != nil {
			return nil, err
		}
		c.wrote = true
		out.Created, out.Sandbox = true, status.Sandbox
	}
	var link struct {
		URL       string     `json:"url"`
		ExpiresAt *time.Time `json:"expires_at"`
	}
	err := c.rest.do(c.ctx, c.token, http.MethodPost, "/api/v1/sandbox/open", nil, nil, &link)
	if err := c.refuse(err, c.notFound); err != nil {
		return nil, err
	}
	out.Link, out.ExpiresAt, out.Next = link.URL, link.ExpiresAt, sandboxNextStep
	return out, nil
}

type sandboxResetOut struct {
	Deleted bool `json:"deleted"`
	Sandbox any  `json:"sandbox,omitempty"`
}

func sandboxReset(c *call, arguments map[string]any) (any, error) {
	var status restSandbox
	if remove, _ := arguments["delete"].(bool); remove {
		err := c.rest.do(c.ctx, c.token, http.MethodDelete, "/api/v1/sandbox", nil, nil, nil)
		if err := c.refuse(err, c.notFound); err != nil {
			return nil, err
		}
		c.wrote = true
		return sandboxResetOut{Deleted: true}, nil
	}
	err := c.rest.do(c.ctx, c.token, http.MethodPost, "/api/v1/sandbox/reset", nil, nil, &status)
	if failure, ok := err.(*restError); ok && failure.Status == http.StatusNotFound {
		return nil, &toolError{noSandboxReset}
	}
	if err := c.refuse(err, c.notFound); err != nil {
		return nil, err
	}
	c.wrote = true
	return sandboxResetOut{Sandbox: status.Sandbox}, nil
}
