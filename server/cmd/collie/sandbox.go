package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/colliedesk/colliedesk/server/internal/auth"
	"github.com/colliedesk/colliedesk/server/internal/database"
	"github.com/colliedesk/colliedesk/server/internal/helpcenter"
	"github.com/colliedesk/colliedesk/server/internal/sandbox"
)

const sandboxUsage = "usage: collie sandbox <create|open|reset|delete> --workspace <slug> [--email <agent>] (open needs --email, delete needs --yes)"

// sandboxCommand manages a workspace's sandbox: sample conversations where replies reach nobody.
func sandboxCommand(ctx context.Context, pool *pgxpool.Pool, origin string, args []string, output io.Writer) error {
	if len(args) == 0 {
		return errors.New(sandboxUsage)
	}
	verb := args[0]
	flags := flag.NewFlagSet("sandbox "+verb, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	workspace := flags.String("workspace", "", "workspace slug")
	email := flags.String("email", "", "agent email")
	yes := flags.Bool("yes", false, "confirm delete")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	switch {
	case verb != "create" && verb != "open" && verb != "reset" && verb != "delete",
		*workspace == "", verb == "open" && *email == "":
		return errors.New(sandboxUsage)
	case verb == "delete" && !*yes:
		return errors.New("delete removes everything in the sandbox and cannot be undone: add --yes")
	}
	if _, err := useServerConfig(ctx, pool); err != nil {
		return err
	}
	domain, err := helpcenter.DomainFromEnv(settings)
	if err != nil {
		return err
	}
	service := auth.New(pool, origin).WithWorkspaceHosts(domain)
	who, err := service.Member(ctx, *workspace, *email)
	if err != nil {
		return err
	}
	if who.Workspace.Sandbox {
		return fmt.Errorf("%q is a sandbox: name the workspace it copies", *workspace)
	}
	ref, found, err := service.SandboxOf(ctx, who.Workspace.ID)
	if err != nil {
		return err
	}
	storage, err := attachmentStorage()
	if err != nil {
		return err
	}
	samples := &sandbox.Service{DB: database.New(pool), Storage: storage}
	switch verb {
	case "create":
		if found {
			_, err = fmt.Fprintf(output, "%s already has a sandbox: %s\n", *workspace, service.SandboxURL(ref.Slug))
			return err
		}
		ref, _, err = service.CreateSandbox(ctx, who)
		if err != nil {
			return err
		}
		if err := samples.Seed(ctx, ref.ID, who.Agent.Email); err != nil {
			return fmt.Errorf("the sandbox was made but its samples were not written (collie sandbox reset writes them): %w", err)
		}
		_, err = fmt.Fprintf(output, "Sandbox %q made: %s\nOpen it with: collie sandbox open --workspace %s --email %s\n", ref.Slug, service.SandboxURL(ref.Slug), *workspace, who.Agent.Email)
		return err
	case "delete":
		if !found {
			_, err = fmt.Fprintf(output, "%s has no sandbox.\n", *workspace)
			return err
		}
		if err := samples.Delete(ctx, ref.ID, who.Workspace.ID); err != nil {
			return err
		}
		_, err = fmt.Fprintf(output, "Sandbox %q deleted.\n", ref.Slug)
		return err
	}
	if !found {
		return fmt.Errorf("%s has no sandbox: make it with collie sandbox create --workspace %s", *workspace, *workspace)
	}
	if verb == "reset" {
		if err := samples.Reset(ctx, ref.ID, who.Agent.Email); err != nil {
			return err
		}
		_, err = fmt.Fprintf(output, "Sandbox %q is back to its samples.\n", ref.Slug)
		return err
	}
	link, err := service.OpenSandbox(ctx, who)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(output, link.URL)
	return err
}
