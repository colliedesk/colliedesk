package mcpserver

import (
	"fmt"
	"net/http"
)

func conversationsBulkUpdate(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		ConversationIDs []string `json:"conversation_ids"`
		Status          string   `json:"status"`
		Assignee        string   `json:"assignee"`
		Group           string   `json:"group"`
		AddTags         []string `json:"add_tags"`
		RemoveTags      []string `json:"remove_tags"`
		Notify          *bool    `json:"notify"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	if args.Status == "" && args.Assignee == "" && args.Group == "" && len(args.AddTags) == 0 && len(args.RemoveTags) == 0 {
		return nil, &toolError{"Nothing to change. Give at least one of status, assignee, group, add_tags or remove_tags."}
	}
	c.notFound = "At least one of the conversations is not in this workspace, so nothing was changed. Use ids from colliedesk_inbox_search."
	changes := map[string]any{}
	if args.Status != "" {
		changes["status"] = args.Status
		if args.Notify != nil {
			changes["notify"] = *args.Notify
		}
	}
	if args.Assignee != "" {
		assignee, err := c.resolveAssignee(args.Assignee)
		if err != nil {
			return nil, err
		}
		changes["assignee_id"] = assignee
	}
	if args.Group != "" {
		group, err := c.resolveGroup(args.Group)
		if err != nil {
			return nil, err
		}
		changes["group_id"] = groupID(group)
	}
	add, err := c.resolveTags(args.AddTags)
	if err != nil {
		return nil, err
	}
	remove, err := c.resolveTags(args.RemoveTags)
	if err != nil {
		return nil, err
	}
	addIDs, removeIDs := make([]string, 0, len(add)), make([]string, 0, len(remove))
	for _, tag := range add {
		addIDs = append(addIDs, tag.ID)
	}
	for _, tag := range remove {
		for _, other := range add {
			if tag.ID == other.ID {
				return nil, &toolError{fmt.Sprintf("The tag %q is in both add_tags and remove_tags. Choose one.", tag.Name)}
			}
		}
		removeIDs = append(removeIDs, tag.ID)
	}
	if len(addIDs) > 0 {
		changes["add_tag_ids"] = addIDs
	}
	if len(removeIDs) > 0 {
		changes["remove_tag_ids"] = removeIDs
	}
	var result struct {
		Updated    int `json:"updated"`
		Told       int `json:"told"`
		Unassigned int `json:"unassigned"`
	}
	if err := c.send(http.MethodPatch, "/api/v1/conversations", map[string]any{"ids": args.ConversationIDs, "changes": changes}, &result); err != nil {
		return nil, err
	}
	out := map[string]any{"updated": result.Updated, "told": result.Told, "conversation_ids": args.ConversationIDs}
	if result.Unassigned > 0 {
		out["unassigned"] = result.Unassigned
		out["hint"] = fmt.Sprintf("%d lost their assignee: that person is not in the group. Call again with assignee to give them to someone.", result.Unassigned)
	}
	return out, nil
}

func conversationsSpam(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		ConversationIDs []string `json:"conversation_ids"`
		Spam            bool     `json:"spam"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	c.notFound = "At least one of the conversations is not in this workspace, so nothing was changed. Use ids from colliedesk_inbox_search."
	var result struct {
		Updated int `json:"updated"`
		Senders []struct {
			Name  string `json:"name"`
			Email string `json:"email"`
		} `json:"senders"`
	}
	if err := c.send(http.MethodPut, "/api/v1/conversations/spam", map[string]any{"ids": args.ConversationIDs, "spam": args.Spam}, &result); err != nil {
		return nil, err
	}
	return map[string]any{"updated": result.Updated, "senders": result.Senders, "conversation_ids": args.ConversationIDs}, nil
}
