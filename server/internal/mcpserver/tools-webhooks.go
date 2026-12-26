package mcpserver

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/domain"
)

type webhookList struct {
	Items           []domain.Webhook `json:"items"`
	Limit           int              `json:"limit"`
	CanStoreSecrets bool             `json:"can_store_secrets"`
}

func (c *call) webhooks() (webhookList, error) {
	var list webhookList
	err := c.get("/api/v1/webhooks", nil, &list)
	if list.Items == nil {
		list.Items = []domain.Webhook{}
	}
	return list, err
}

// namedWebhook finds the webhook an agent names, by id or by name ignoring case.
func (c *call) namedWebhook(who string) (domain.Webhook, error) {
	who = strings.TrimSpace(who)
	if who == "" {
		return domain.Webhook{}, &toolError{"Name the webhook in webhook, by its name or id (colliedesk_webhooks_get)."}
	}
	list, err := c.webhooks()
	if err != nil {
		return domain.Webhook{}, err
	}
	var named []domain.Webhook
	names := make([]string, 0, len(list.Items))
	for _, hook := range list.Items {
		if strings.EqualFold(hook.ID, who) {
			return hook, nil
		}
		if strings.EqualFold(hook.Name, who) {
			named = append(named, hook)
		}
		names = append(names, hook.Name)
	}
	switch {
	case len(named) == 1:
		return named[0], nil
	case len(named) > 1:
		each := make([]string, len(named))
		for i, hook := range named {
			each[i] = hook.ID + " (" + hook.URL + ")"
		}
		return domain.Webhook{}, &toolError{fmt.Sprintf("Several webhooks are named %q; pass the id of the one you mean: %s.", who, strings.Join(each, ", "))}
	case len(names) == 0:
		return domain.Webhook{}, &toolError{fmt.Sprintf("No webhook is named %q: this workspace has none (colliedesk_webhook_save creates one).", who)}
	}
	return domain.Webhook{}, &toolError{fmt.Sprintf("No webhook is named %q. Webhooks: %s.", who, strings.Join(names, ", "))}
}

func webhookPath(hook domain.Webhook, rest string) string {
	return "/api/v1/webhooks/" + url.PathEscape(hook.ID) + rest
}

type webhookSentBody struct {
	Body string `json:"body"`
}

// webhookDeliveryOut is a delivery of the log. What was sent holds what customers wrote, so it is only
// ever under untrusted_customer_content.
type webhookDeliveryOut struct {
	domain.WebhookDelivery
	Body      *struct{}        `json:"body,omitempty"`
	Untrusted *webhookSentBody `json:"untrusted_customer_content,omitempty"`
}

func deliveryOut(delivery domain.WebhookDelivery, bodies bool) webhookDeliveryOut {
	out := webhookDeliveryOut{WebhookDelivery: delivery}
	if out.Log == nil {
		out.Log = []domain.WebhookAttempt{}
	}
	if bodies && delivery.Body != nil {
		out.Untrusted = &webhookSentBody{Body: *delivery.Body}
	}
	return out
}

func webhooksGet(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		Webhook string   `json:"webhook"`
		Status  []string `json:"status"`
		Page    int      `json:"page"`
		Bodies  bool     `json:"bodies"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	if args.Webhook == "" {
		if len(args.Status) > 0 || args.Page > 0 || args.Bodies {
			return nil, &toolError{"status, page and bodies read one webhook's log: name it in webhook."}
		}
		list, err := c.webhooks()
		if err != nil {
			return nil, err
		}
		return map[string]any{"webhooks": list.Items, "limit": list.Limit, "can_store_secrets": list.CanStoreSecrets}, nil
	}
	hook, err := c.namedWebhook(args.Webhook)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	if len(args.Status) > 0 {
		query.Set("status", strings.Join(args.Status, ","))
	}
	if args.Page > 0 {
		query.Set("page", strconv.Itoa(args.Page))
	}
	var page struct {
		Items   []domain.WebhookDelivery `json:"items"`
		HasMore bool                     `json:"has_more"`
	}
	if err := c.get(webhookPath(hook, "/deliveries"), query, &page); err != nil {
		return nil, err
	}
	deliveries := make([]webhookDeliveryOut, 0, len(page.Items))
	for _, delivery := range page.Items {
		deliveries = append(deliveries, deliveryOut(delivery, args.Bodies))
	}
	return map[string]any{"webhook": hook, "deliveries": deliveries, "has_more": page.HasMore}, nil
}

type webhookSaveArgs struct {
	Webhook        string   `json:"webhook"`
	Name           string   `json:"name"`
	URL            string   `json:"url"`
	Events         []string `json:"events"`
	IncludeMessage *bool    `json:"include_message"`
}

func (a webhookSaveArgs) changes() map[string]any {
	change := map[string]any{}
	if a.Name != "" {
		change["name"] = a.Name
	}
	if a.URL != "" {
		change["url"] = a.URL
	}
	if a.Events != nil {
		change["events"] = a.Events
	}
	if a.IncludeMessage != nil {
		change["include_message"] = *a.IncludeMessage
	}
	return change
}

func webhookCreate(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[webhookSaveArgs](arguments)
	if err != nil {
		return nil, err
	}
	if args.Name == "" || args.URL == "" || args.Webhook != "" {
		return nil, &toolError{"create takes name, url and, optionally, events and include_message."}
	}
	if args.Events == nil {
		args.Events = domain.WebhookEvents
	}
	var made struct {
		Webhook domain.Webhook `json:"webhook"`
		Secret  string         `json:"secret"`
	}
	if err := c.send(http.MethodPost, "/api/v1/webhooks", args.changes(), &made); err != nil {
		return nil, err
	}
	return map[string]any{"webhook": made.Webhook, "secret": made.Secret}, nil
}

// changeWebhook applies change to the webhook as it was just read.
func (c *call) changeWebhook(hook domain.Webhook, change map[string]any) (any, error) {
	change["updated_at"] = hook.UpdatedAt
	var changed domain.Webhook
	if err := c.send(http.MethodPatch, webhookPath(hook, ""), change, &changed); err != nil {
		return nil, err
	}
	return map[string]any{"webhook": changed}, nil
}

// existingWebhook reads the webhook an action of colliedesk_webhook_save names. Only edit changes
// anything else.
func (c *call) existingWebhook(arguments map[string]any, edits bool) (domain.Webhook, webhookSaveArgs, error) {
	args, err := decodeArguments[webhookSaveArgs](arguments)
	if err != nil {
		return domain.Webhook{}, args, err
	}
	if !edits && len(args.changes()) > 0 {
		return domain.Webhook{}, args, &toolError{"This action takes only webhook; change name, url, events or include_message with action edit."}
	}
	hook, err := c.namedWebhook(args.Webhook)
	return hook, args, err
}

func webhookEdit(c *call, arguments map[string]any) (any, error) {
	hook, args, err := c.existingWebhook(arguments, true)
	if err != nil {
		return nil, err
	}
	change := args.changes()
	if len(change) == 0 {
		return nil, &toolError{"Nothing to change. Give name, url, events or include_message."}
	}
	return c.changeWebhook(hook, change)
}

func webhookOn(c *call, arguments map[string]any) (any, error) {
	hook, _, err := c.existingWebhook(arguments, false)
	if err != nil {
		return nil, err
	}
	return c.changeWebhook(hook, map[string]any{"enabled": true})
}

func webhookOff(c *call, arguments map[string]any) (any, error) {
	hook, _, err := c.existingWebhook(arguments, false)
	if err != nil {
		return nil, err
	}
	return c.changeWebhook(hook, map[string]any{"enabled": false})
}

func webhookRotate(c *call, arguments map[string]any) (any, error) {
	hook, _, err := c.existingWebhook(arguments, false)
	if err != nil {
		return nil, err
	}
	var rotated struct {
		Secret         string `json:"secret"`
		OldSecretUntil string `json:"old_secret_until"`
	}
	if err := c.send(http.MethodPost, webhookPath(hook, "/secret"), nil, &rotated); err != nil {
		return nil, err
	}
	return map[string]any{"secret": rotated.Secret, "old_secret_until": rotated.OldSecretUntil}, nil
}

type webhookSendArgs struct {
	Webhook     string   `json:"webhook"`
	DeliveryIDs []string `json:"delivery_ids"`
	AllFailed   bool     `json:"all_failed"`
}

func webhookTest(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[webhookSendArgs](arguments)
	if err != nil {
		return nil, err
	}
	if len(args.DeliveryIDs) > 0 || args.AllFailed {
		return nil, &toolError{"test takes only webhook; delivery_ids and all_failed go with resend."}
	}
	hook, err := c.namedWebhook(args.Webhook)
	if err != nil {
		return nil, err
	}
	var sent struct {
		Delivery domain.WebhookDelivery `json:"delivery"`
	}
	if err := c.send(http.MethodPost, webhookPath(hook, "/test"), nil, &sent); err != nil {
		return nil, err
	}
	return map[string]any{"delivery": deliveryOut(sent.Delivery, false)}, nil
}

func webhookResend(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[webhookSendArgs](arguments)
	if err != nil {
		return nil, err
	}
	if args.AllFailed == (len(args.DeliveryIDs) > 0) {
		return nil, &toolError{"resend takes delivery_ids (from colliedesk_webhooks_get) or all_failed true, not both."}
	}
	hook, err := c.namedWebhook(args.Webhook)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"all_failed": true}
	if !args.AllFailed {
		body = map[string]any{"delivery_ids": args.DeliveryIDs}
	}
	var queued struct {
		Queued int `json:"queued"`
	}
	if err := c.send(http.MethodPost, webhookPath(hook, "/deliveries/resend"), body, &queued); err != nil {
		return nil, err
	}
	return map[string]any{"queued": queued.Queued}, nil
}

func webhookDelete(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		Webhook string `json:"webhook"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	hook, err := c.namedWebhook(args.Webhook)
	if err != nil {
		return nil, err
	}
	if err := c.send(http.MethodDelete, webhookPath(hook, ""), nil, nil); err != nil {
		return nil, err
	}
	return map[string]any{"deleted": hook.Name}, nil
}
