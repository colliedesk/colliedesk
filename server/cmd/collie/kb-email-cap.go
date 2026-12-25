package main

import (
	"errors"
	"strconv"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/configerr"
	"github.com/colliedesk/colliedesk/server/internal/domain"
)

// kbEmailCapsFromEnv reads kb_email.max_per_sender_per_hour and kb_email.max_per_workspace_per_hour:
// how many mails to the knowledge base address make drafts in an hour, from one member and from the
// whole workspace (docs/self-host/email.md).
func kbEmailCapsFromEnv(getenv func(string) string) (domain.KBEmailCaps, error) {
	read := func(key string, fallback int) (int, error) {
		value := strings.TrimSpace(getenv(key))
		if value == "" {
			return fallback, nil
		}
		count, err := strconv.Atoi(value)
		if err != nil || count < 1 || count > domain.MaxKBEmailCap {
			return 0, configerr.Say("kb_email_cap_invalid", configerr.Params{"key": key, "max": domain.MaxKBEmailCap})
		}
		return count, nil
	}
	var caps domain.KBEmailCaps
	var senderErr, workspaceErr error
	caps.PerSender, senderErr = read("kb_email.max_per_sender_per_hour", domain.DefaultKBEmailPerSender)
	caps.PerWorkspace, workspaceErr = read("kb_email.max_per_workspace_per_hour", domain.DefaultKBEmailPerWorkspace)
	return caps, errors.Join(senderErr, workspaceErr)
}
