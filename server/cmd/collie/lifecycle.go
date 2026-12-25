package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/email"
	"github.com/colliedesk/colliedesk/server/internal/lifecycle"
	"github.com/colliedesk/colliedesk/server/internal/mailgate"
	"github.com/jackc/pgx/v5/pgxpool"
)

const lifecycleUsage = "usage: collie lifecycle run [--now <RFC3339 time, for example 2026-12-05T09:00:00Z>]"

// lifecycleCommand runs one pass of the trial email sequence (#242) now, or as if it were --now (to check the
// sequence on a test server). It sends what is due, as the server's own pass does, and needs the same
// settings: lifecycle.from and outbound mail. The Founding count is not known here, so E6 waits for the
// server's pass and E7 names no number of places.
func lifecycleCommand(ctx context.Context, pool *pgxpool.Pool, origin string, args []string, output io.Writer) error {
	if len(args) == 0 || args[0] != "run" {
		return errors.New(lifecycleUsage)
	}
	flags := flag.NewFlagSet("lifecycle run", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	nowText := flags.String("now", "", "the time the pass runs at, RFC3339")
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 {
		return errors.New(lifecycleUsage)
	}
	now := clock().UTC()
	if *nowText != "" {
		parsed, err := time.Parse(time.RFC3339, *nowText)
		if err != nil {
			return fmt.Errorf("--now must be an RFC3339 time with a zone, for example 2026-12-05T09:00:00Z: %w", err)
		}
		now = parsed.UTC()
	}
	if _, err := useServerConfig(ctx, pool); err != nil {
		return err
	}
	mailConfig, err := email.ConfigFromEnv(settings)
	if err != nil {
		return err
	}
	if !mailConfig.SMTP.Configured() || settings("lifecycle.from") == "" {
		return lifecycle.ErrNoMailer
	}
	var since *time.Time
	if value := settings("lifecycle.since"); value != "" {
		parsed, err := time.Parse(time.RFC3339, value)
		if err != nil {
			return fmt.Errorf("lifecycle.since must be an RFC3339 time: %w", err)
		}
		since = &parsed
	}
	db := database.New(pool)
	service := lifecycle.New(lifecycle.Config{DB: db, Mailer: mailgate.Gate{DB: db, SMTP: email.SMTPSender{Config: mailConfig.SMTP}},
		From: settings("lifecycle.from"), ReplyTo: settings("lifecycle.reply_to"), ReplyWorkspace: settings("lifecycle.reply_workspace"),
		Origin: origin, HelpCenterDomain: settings("HELP_CENTER_DOMAIN"), Since: since, Now: func() time.Time { return now }})
	sent, err := service.RunOnce(ctx)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(output, "trial emails at %s: %d sent\n", now.Format(time.RFC3339), sent)
	return err
}
