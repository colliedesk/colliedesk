// Package registry lists the channel types this server runs. It is the one place that imports the
// type packages: adding a type is one line here (docs/internals/channels.md).
package registry

import (
	"github.com/colliedesk/colliedesk/server/internal/channels"
	"github.com/colliedesk/colliedesk/server/internal/channels/channelemail"
	"github.com/colliedesk/colliedesk/server/internal/channels/hcrequest"
	"github.com/colliedesk/colliedesk/server/internal/channels/helpchat"
	"github.com/colliedesk/colliedesk/server/internal/channels/webform"
	"github.com/colliedesk/colliedesk/server/internal/channels/zalo"
)

// Config is what the types need of the server.
type Config struct {
	Email    channelemail.Config
	HelpChat helpchat.Config
	// HelpCenterRequest is a help center's request channel's.
	HelpCenterRequest hcrequest.Config
	Zalo              zalo.Config
}

// New returns the registry of every type, in the order the web app lists them.
func New(config Config) *channels.Registry {
	registry, err := channels.NewRegistry(
		channelemail.New(config.Email),
		webform.New(),
		helpchat.New(config.HelpChat),
		hcrequest.New(config.HelpCenterRequest),
		zalo.New(config.Zalo),
	)
	if err != nil {
		panic(err) // a programming error: the list above is fixed
	}
	return registry
}
