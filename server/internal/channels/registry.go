package channels

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
)

// scopeKey is what conversations.channel_scope and channel_ai_levels.scope hold.
var scopeKey = regexp.MustCompile(`^[a-z_]{1,40}$`)

// Errors of the frame, the same for every type.
var (
	ErrUnknownType = errors.New("unknown channel type")
	ErrNotFound    = errors.New("channel not found")
	ErrChannelOff  = errors.New("the channel is off")
	// ErrChannelCannotSend means a conversation cannot start on the channel: its type sends no replies of its own.
	ErrChannelCannotSend = errors.New("a conversation cannot start on this channel")
	ErrExternalAccount   = errors.New("that account is connected to another channel")
	// ErrConflict means another change of the same channels won a race; trying again works.
	ErrConflict = errors.New("another change of these channels was made at the same moment")
	// ErrNoRegistry means a store was asked to route a reply without the channel registry.
	ErrNoRegistry = errors.New("the channel registry is not configured")
)

// NameTakenError refuses a name a live channel of the same type has, naming that channel.
type NameTakenError struct{ ChannelID, ChannelName string }

func (e *NameTakenError) Error() string {
	return "the channel " + e.ChannelName + " already has this name"
}

// HeldError refuses to remove a channel that still holds messages that arrived while it was off:
// removed, they would be out of reach in the app and still count toward storage.
// Queued of them belong to cards of the intake queue still to be decided, which are decided there.
type HeldError struct{ Count, Queued int }

func (e *HeldError) Error() string {
	noun := "messages"
	if e.Count == 1 {
		noun = "message"
	}
	if e.Queued > 0 {
		return fmt.Sprintf("the channel holds %d %s, %d of them in cards of the intake queue still to be decided", e.Count, noun, e.Queued)
	}
	return fmt.Sprintf("the channel holds %d %s that arrived while it was off", e.Count, noun)
}

// Registry is the set of channel types this server runs, in the order the web app lists them.
type Registry struct {
	order    []Type
	adapters map[Type]Adapter
}

// NewRegistry registers adapters in order. A type registered twice, or a definition without a
// type, is a programming error.
func NewRegistry(adapters ...Adapter) (*Registry, error) {
	r := &Registry{adapters: map[Type]Adapter{}}
	for _, adapter := range adapters {
		definition := adapter.Definition()
		if definition.Type == "" {
			return nil, errors.New("channel adapter without a type")
		}
		if _, ok := r.adapters[definition.Type]; ok {
			return nil, fmt.Errorf("channel type %s registered twice", definition.Type)
		}
		if definition.WhenOff != OffHold && definition.WhenOff != OffRefuse {
			return nil, fmt.Errorf("channel type %s: WhenOff must be %q or %q", definition.Type, OffHold, OffRefuse)
		}
		for _, scope := range definition.Scopes {
			if !scopeKey.MatchString(scope) {
				return nil, fmt.Errorf("channel type %s: scope %q must be 1 to 40 lower-case letters and underscores (conversations and AI levels store it)", definition.Type, scope)
			}
		}
		for _, scope := range definition.SharedScopes {
			if !slices.Contains(definition.Scopes, scope) {
				return nil, fmt.Errorf("channel type %s: shared scope %q must be one of its scopes", definition.Type, scope)
			}
		}
		for _, scope := range definition.IntakeScopes {
			rules, ok := definition.Defaults.Scopes[scope]
			if !slices.Contains(definition.Scopes, scope) || !ok || rules.Gather == nil {
				return nil, fmt.Errorf("channel type %s: intake scope %q must be one of its scopes and collect its messages (a Gather in Defaults)", definition.Type, scope)
			}
		}
		if adapter.Outbound() == nil && definition.RepliesVia == "" {
			return nil, fmt.Errorf("channel type %s sends nothing and names no type that sends its replies", definition.Type)
		}
		r.order = append(r.order, definition.Type)
		r.adapters[definition.Type] = adapter
	}
	for _, t := range r.order {
		if via := r.adapters[t].Definition().RepliesVia; via != "" {
			if carrier, ok := r.adapters[via]; !ok || carrier.Outbound() == nil {
				return nil, fmt.Errorf("channel type %s replies via %s, which is not registered or sends nothing", t, via)
			}
		}
	}
	return r, nil
}

// Fallback is the adapter of a fallback type: one that sends (an OutboundPart) and names a carrier in
// RepliesVia. Its replies go through its own sender while it can reach the customer now, and leave
// by the carrier otherwise (DeliveryFallback, OutcomeFallback).
func (r *Registry) Fallback(t Type) (Adapter, bool) {
	adapter, ok := r.Adapter(t)
	if !ok || adapter.Outbound() == nil || adapter.Definition().RepliesVia == "" {
		return nil, false
	}
	return adapter, true
}

// Types lists the registered types in order.
func (r *Registry) Types() []Type { return append([]Type(nil), r.order...) }

// Adapter returns the adapter of a type.
func (r *Registry) Adapter(t Type) (Adapter, bool) {
	if r == nil {
		return nil, false
	}
	adapter, ok := r.adapters[t]
	return adapter, ok
}

// Definitions lists every type's definition in order.
func (r *Registry) Definitions() []Definition {
	definitions := make([]Definition, 0, len(r.order))
	for _, t := range r.order {
		definitions = append(definitions, r.adapters[t].Definition())
	}
	return definitions
}

// ReplyType is the type whose channel carries a reply on a conversation that came through origin:
// the type it names in RepliesVia (for a fallback type too, which tries its own sender first, see
// Fallback), origin itself when it sends, or, for an origin that is no registered type (an agent's
// conversation, an import), the type that carries other replies.
func (r *Registry) ReplyType(origin Type) (Type, bool) {
	if r == nil {
		return "", false
	}
	if adapter, ok := r.adapters[origin]; ok {
		definition := adapter.Definition()
		if definition.RepliesVia != "" || adapter.Outbound() == nil {
			return definition.RepliesVia, true
		}
		return origin, true
	}
	for _, t := range r.order {
		adapter := r.adapters[t]
		if adapter.Definition().CarriesOtherReplies && adapter.Outbound() != nil {
			return t, true
		}
	}
	return "", false
}
