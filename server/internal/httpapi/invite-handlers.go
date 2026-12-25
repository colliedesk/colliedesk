package httpapi

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/mail"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/colliedesk/colliedesk/server/internal/auth"
)

// createInvite invites someone with roles, for a person or an agent token holding team:invite and every
// permission of those roles. The one-time link is in this answer only.
func (a *API) createInvite(response http.ResponseWriter, request *http.Request) {
	var input struct {
		Email       string   `json:"email"`
		RoleIDs     []string `json:"role_ids"`
		Roles       []string `json:"roles"`
		RoleCeiling *string  `json:"role_ceiling"`
	}
	if err := decodeJSON(request, &input); err != nil || strings.TrimSpace(input.Email) == "" {
		writeError(response, http.StatusBadRequest, "invalid_request", "An email is required, with role_ids or roles (names) when the invite gives more than the Agent role.")
		return
	}
	if input.RoleCeiling != nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "role_ceiling was replaced by roles: send role_ids, or roles by name, for example [\"Agent\"].")
		return
	}
	if len(input.RoleIDs) > 0 && len(input.Roles) > 0 {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send role_ids or roles (names), not both.")
		return
	}
	key := append([]string{input.Email, "ids"}, slices.Sorted(slices.Values(input.RoleIDs))...)
	key = append(append(key, "names"), slices.Sorted(slices.Values(input.Roles))...)
	// A repeat of one press (the same Idempotency-Key) answers the same invite without its link: the link is
	// shown once and stored only as a hash.
	a.createOnce(response, request, createInviteOperation, key, func(ctx context.Context) (any, error) {
		invite, link, err := a.auth.CreateInvite(ctx, principal(request), input.Email, input.RoleIDs, input.Roles)
		if errors.Is(err, auth.ErrInvalidInviteEmail) {
			writeError(response, http.StatusBadRequest, "invalid_request", "An invite needs an email address.")
			return nil, errAnswered
		}
		if err != nil {
			writeStoreError(response, err)
			return nil, errAnswered
		}
		a.recordFunnel("teammate_invited", principal(request).Workspace.ID, nil)
		return shownOnce{shown: map[string]any{"invite": invite, "url": link}, kept: map[string]any{"invite": invite}}, nil
	})
}

// canEmail is whether this server can email invite links: it has a relay and a sender domain.
func (a *API) canEmail() bool {
	return a.config.Email.SMTP.Configured() && a.config.Email.MailFromDomain != ""
}

func (a *API) listInvites(response http.ResponseWriter, request *http.Request) {
	overview, err := a.auth.InviteOverview(request.Context(), principal(request).Workspace.ID)
	if err != nil {
		writeStoreError(response, err)
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"items": overview.Invites, "can_email": a.canEmail(), "seats_left": overview.SeatsLeft})
}

// maxInviteEmails is how many addresses one press invites.
const maxInviteEmails = 50

// inviteDelivery reads delivery: "", "email" or "link"; false after answering a refusal.
func inviteDelivery(response http.ResponseWriter, delivery *string) (string, bool) {
	if delivery == nil {
		return "", true
	}
	if *delivery != auth.DeliveryEmail && *delivery != auth.DeliveryLink {
		writeError(response, http.StatusBadRequest, "invalid_request", "delivery is \"email\" or \"link\".")
		return "", false
	}
	return *delivery, true
}

// publicDomain matches an address whose domain is a name with a dot: not "bob@acme", "@localhost" or an IP
// literal. Only invites of several people ask for it; a mail server of one's own may know more.
var publicDomain = regexp.MustCompile(`@([\p{L}\p{M}\p{N}]([\p{L}\p{M}\p{N}-]*[\p{L}\p{M}\p{N}])?\.)+[\p{L}\p{M}\p{N}]([\p{L}\p{M}\p{N}-]*[\p{L}\p{M}\p{N}])?$`)

// inviteAddress reads one typed address, "a@b.example" or "Name <a@b.example>", lower case.
func inviteAddress(input string) auth.InviteAddress {
	// A control character is never part of an address, and the database keeps no NUL: it is not echoed back.
	control := func(r rune) bool { return unicode.IsControl(r) && !unicode.IsSpace(r) }
	if strings.ContainsFunc(input, control) {
		return auth.InviteAddress{Input: strings.Map(func(r rune) rune {
			if control(r) {
				return -1
			}
			return r
		}, input)}
	}
	address := auth.InviteAddress{Input: input}
	if parsed, err := mail.ParseAddress(strings.TrimSpace(input)); err == nil && plainAddress(parsed.Address) && publicDomain.MatchString(parsed.Address) {
		address.Email = strings.ToLower(parsed.Address)
	}
	return address
}

// createInvites invites several people at once and answers what happened to each address.
func (a *API) createInvites(response http.ResponseWriter, request *http.Request) {
	var input struct {
		Emails   []string `json:"emails"`
		RoleIDs  []string `json:"role_ids"`
		Roles    []string `json:"roles"`
		Delivery *string  `json:"delivery"`
	}
	if err := decodeJSON(request, &input); err != nil || len(input.Emails) == 0 || len(input.Emails) > maxInviteEmails {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send emails, 1 to 50 addresses, with role_ids or roles (names) when the invites give more than the Agent role.")
		return
	}
	if len(input.RoleIDs) > 0 && len(input.Roles) > 0 {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send role_ids or roles (names), not both.")
		return
	}
	delivery, ok := inviteDelivery(response, input.Delivery)
	if !ok {
		return
	}
	addresses := make([]auth.InviteAddress, len(input.Emails))
	for index, typed := range input.Emails {
		addresses[index] = inviteAddress(typed)
	}
	key := append([]string{delivery, "emails"}, input.Emails...)
	key = append(append(key, "ids"), slices.Sorted(slices.Values(input.RoleIDs))...)
	key = append(append(key, "names"), slices.Sorted(slices.Values(input.Roles))...)
	a.createOnce(response, request, createInvitesOperation, key, func(ctx context.Context) (any, error) {
		batch, err := a.auth.CreateInvites(ctx, principal(request), auth.NewInvites{
			Addresses: addresses, RoleIDs: input.RoleIDs, RoleNames: input.Roles, Delivery: delivery, CanEmail: a.canEmail()})
		if err != nil {
			writeInviteError(response, err)
			return nil, errAnswered
		}
		kept := batch
		kept.Items = slices.Clone(batch.Items)
		for index, item := range kept.Items {
			if item.Outcome == auth.OutcomeInvited {
				a.recordFunnel("teammate_invited", principal(request).Workspace.ID, nil)
			}
			if item.URL != nil {
				kept.Items[index].URL = nil
				kept.Items[index].Message = "Invited. The link was shown once: copy a new one from the invite."
			}
		}
		return shownOnce{shown: batch, kept: kept}, nil
	})
}

// resendInvite emails an invite again or makes another link of it.
func (a *API) resendInvite(response http.ResponseWriter, request *http.Request) {
	var input struct {
		Delivery *string `json:"delivery"`
	}
	if err := decodeJSON(request, &input); err != nil {
		writeError(response, http.StatusBadRequest, "invalid_request", "Send {} or {\"delivery\": \"email\" or \"link\"}.")
		return
	}
	delivery, ok := inviteDelivery(response, input.Delivery)
	if !ok {
		return
	}
	id := request.PathValue("id")
	a.createOnce(response, request, resendInviteOperation, []string{id, delivery}, func(ctx context.Context) (any, error) {
		invite, link, err := a.auth.ResendInvite(ctx, principal(request), id, delivery, a.canEmail())
		if err != nil {
			writeInviteError(response, err)
			return nil, errAnswered
		}
		var url *string
		if link != "" {
			url = &link
		}
		return shownOnce{shown: map[string]any{"invite": invite, "url": url}, kept: map[string]any{"invite": invite, "url": nil}}, nil
	})
}

// writeInviteError answers the refusals of inviting and sending again.
func writeInviteError(response http.ResponseWriter, err error) {
	var tooSoon *auth.ResendTooSoonError
	var capped *auth.InviteEmailLimitError
	switch {
	case errors.Is(err, auth.ErrInviteNotFound):
		writeError(response, http.StatusNotFound, "not_found", "The invite was not found.")
	case errors.Is(err, auth.ErrInviteJoined):
		writeError(response, http.StatusConflict, "invite_joined", "They already joined: nothing was sent.")
	case errors.Is(err, auth.ErrInviteRevoked):
		writeError(response, http.StatusConflict, "invite_revoked", "This invite was revoked. Invite them again to make a new one.")
	case errors.Is(err, auth.ErrAddressNotSendable):
		writeError(response, http.StatusConflict, "email_not_available", "This address cannot be emailed. Use delivery \"link\" and send the link yourself.")
	case errors.Is(err, auth.ErrEmailNotAvailable):
		writeError(response, http.StatusConflict, "email_not_available", "This server cannot send email. Use delivery \"link\" and send each person their link yourself.")
	case errors.As(err, &tooSoon):
		response.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(tooSoon.Wait.Seconds()))))
		writeError(response, http.StatusTooManyRequests, "resend_too_soon", "This invite was emailed less than a minute ago. Try again in a moment.")
	case errors.As(err, &capped):
		response.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(capped.Wait.Seconds()))))
		writeError(response, http.StatusTooManyRequests, "email_limit", err.Error())
	default:
		writeStoreError(response, err)
	}
}

func (a *API) revokeInvite(response http.ResponseWriter, request *http.Request) {
	ok, err := a.auth.RevokeInvite(request.Context(), principal(request).Workspace.ID, request.PathValue("id"))
	if errors.Is(err, auth.ErrInviteJoined) {
		writeError(response, http.StatusConflict, "invite_joined", "They already joined. Deactivate them to end their access.")
		return
	}
	if err != nil {
		writeStoreError(response, err)
		return
	}
	if !ok {
		writeError(response, http.StatusNotFound, "not_found", "The invite was not found.")
		return
	}
	response.WriteHeader(http.StatusNoContent)
}
