package mcpserver

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/colliedesk/colliedesk/server/internal/domain"
)

type restGroup struct {
	ID                string                `json:"id"`
	Name              string                `json:"name"`
	Description       string                `json:"description"`
	Mine              bool                  `json:"mine"`
	ArchivedAt        *string               `json:"archived_at"`
	MemberCount       int                   `json:"member_count"`
	Members           []domain.GroupMember  `json:"members"`
	Waiting           []domain.GroupWaiting `json:"waiting"`
	OpenConversations *int                  `json:"open_conversations"`
	Conversations     *int                  `json:"conversations"`
	ImportedFrom      *string               `json:"imported_from"`
	UpdatedAt         string                `json:"updated_at"`
}

type groupWaitingOut struct {
	Name    string `json:"name"`
	Email   string `json:"email"`
	Invited bool   `json:"invited"`
	// InactiveAtSource: they may have left, so they are invited only when the person asks.
	InactiveAtSource bool `json:"inactive_at_source,omitempty"`
}

type groupOut struct {
	ID                string               `json:"id"`
	Name              string               `json:"name"`
	Description       string               `json:"description"`
	Mine              bool                 `json:"mine"`
	Archived          bool                 `json:"archived"`
	MemberCount       int                  `json:"member_count"`
	Members           []domain.GroupMember `json:"members,omitempty"`
	Waiting           []groupWaitingOut    `json:"waiting,omitempty"`
	OpenConversations *int                 `json:"open_conversations,omitempty"`
	Conversations     *int                 `json:"conversations,omitempty"`
	ImportedFrom      string               `json:"imported_from,omitempty"`
	UpdatedAt         string               `json:"updated_at"`
}

func (g restGroup) out() groupOut {
	out := groupOut{ID: g.ID, Name: g.Name, Description: g.Description, Mine: g.Mine, Archived: g.ArchivedAt != nil, MemberCount: g.MemberCount,
		Members: g.Members, OpenConversations: g.OpenConversations, Conversations: g.Conversations, UpdatedAt: g.UpdatedAt}
	for _, person := range g.Waiting {
		out.Waiting = append(out.Waiting, groupWaitingOut{Name: person.Name, Email: person.Email, Invited: person.Invited, InactiveAtSource: person.InactiveAtSource})
	}
	if g.ImportedFrom != nil {
		out.ImportedFrom = *g.ImportedFrom
	}
	return out
}

func (c *call) groupList(query url.Values) ([]restGroup, error) {
	var list struct {
		Items []restGroup `json:"items"`
	}
	if err := c.get("/api/v1/groups", query, &list); err != nil {
		return nil, err
	}
	return list.Items, nil
}

// namedGroup finds a group by id or by name ignoring case, one in use before an archived one. Two
// archived groups of the same name are not guessed between.
func namedGroup(groups []restGroup, who string) (restGroup, error) {
	who = strings.TrimSpace(who)
	var inUse, archived []restGroup
	for _, group := range groups {
		switch {
		case strings.EqualFold(group.ID, who):
			return group, nil
		case !strings.EqualFold(group.Name, who):
		case group.ArchivedAt == nil:
			inUse = append(inUse, group)
		default:
			archived = append(archived, group)
		}
	}
	matches := inUse
	if len(matches) == 0 {
		matches = archived
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) > 1 {
		ids := make([]string, len(matches))
		for i, group := range matches {
			ids[i] = group.ID
		}
		return restGroup{}, &toolError{fmt.Sprintf("More than one group is named %q. Use an id: %s.", who, strings.Join(ids, ", "))}
	}
	names := make([]string, 0, len(groups))
	for _, group := range groups {
		if group.ArchivedAt == nil {
			names = append(names, group.Name)
		}
	}
	if len(names) == 0 {
		return restGroup{}, &toolError{fmt.Sprintf("No group is named %q: this workspace has none in use (colliedesk_group_save creates one).", who)}
	}
	return restGroup{}, &toolError{fmt.Sprintf("No group is named %q. Groups: %s.", who, strings.Join(names, ", "))}
}

// resolveGroup turns what a model wrote into a group; nil for "none".
func (c *call) resolveGroup(who string) (*restGroup, error) {
	if strings.EqualFold(strings.TrimSpace(who), domain.GroupFilterNone) {
		return nil, nil
	}
	groups, err := c.groupList(nil)
	if err != nil {
		return nil, err
	}
	group, err := namedGroup(groups, who)
	if err != nil {
		return nil, err
	}
	// Not refused here: a conversation already in the group keeps it.
	if group.ArchivedAt != nil {
		c.archivedGroup = group.Name
	}
	return &group, nil
}

// groupID is the group_id a change sends for resolveGroup's answer.
func groupID(group *restGroup) *string {
	if group == nil {
		return nil
	}
	return &group.ID
}

// groupFilter is the group argument of a search as the API takes it: ids, "mine" and "none".
func (c *call) groupFilter(names []string) (string, error) {
	var groups []restGroup
	values := make([]string, 0, len(names))
	for _, name := range names {
		if keyword := strings.ToLower(strings.TrimSpace(name)); keyword == domain.GroupFilterMine || keyword == domain.GroupFilterNone {
			values = append(values, keyword)
			continue
		}
		if groups == nil {
			list, err := c.groupList(nil)
			if err != nil {
				return "", err
			}
			groups = list
		}
		group, err := namedGroup(groups, name)
		if err != nil {
			return "", err
		}
		values = append(values, group.ID)
	}
	return strings.Join(values, ","), nil
}

func groupsList(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[struct {
		IncludeArchived bool `json:"include_archived"`
		Counts          bool `json:"counts"`
	}](arguments)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	if !args.IncludeArchived {
		query.Set("archived", "false")
	}
	if args.Counts {
		query.Set("counts", "true")
	}
	groups, err := c.groupList(query)
	if err != nil {
		return nil, err
	}
	out := make([]groupOut, 0, len(groups))
	for _, group := range groups {
		out = append(out, group.out())
	}
	return map[string]any{"groups": out}, nil
}

type groupSaveArgs struct {
	Group          string   `json:"group"`
	Name           string   `json:"name"`
	Description    *string  `json:"description"`
	Members        []string `json:"members"`
	AddMembers     []string `json:"add_members"`
	RemoveMembers  []string `json:"remove_members"`
	DismissWaiting []string `json:"dismiss_waiting"`
}

func (a groupSaveArgs) changesPeople() bool {
	return a.Members != nil || len(a.AddMembers)+len(a.RemoveMembers)+len(a.DismissWaiting) > 0
}

// memberIDs turns names, emails, ids and "me" into team member ids, each once. People already in the
// group are matched first, so one of them is found even when the name is shared with someone outside it.
func (c *call) memberIDs(people []string, inGroup []domain.GroupMember) ([]string, error) {
	ids := make([]string, 0, len(people))
	for _, who := range people {
		who = strings.TrimSpace(who)
		var held []string
		for _, member := range inGroup {
			if strings.EqualFold(member.ID, who) || strings.EqualFold(member.Email, who) || strings.EqualFold(strings.TrimSpace(member.Name), who) {
				held = append(held, member.ID)
			}
		}
		id := ""
		if len(held) == 1 {
			id = held[0]
		} else {
			found, err := c.resolveAssignee(who)
			if err != nil {
				return nil, err
			}
			if found == nil {
				return nil, &toolError{"\"unassigned\" is not a team member. Name people by name, email, id or me."}
			}
			id = *found
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func groupCreate(c *call, arguments map[string]any) (any, error) {
	args, err := decodeArguments[groupSaveArgs](arguments)
	if err != nil {
		return nil, err
	}
	if args.Name == "" || args.Group != "" || len(args.AddMembers)+len(args.RemoveMembers)+len(args.DismissWaiting) > 0 {
		return nil, &toolError{"create takes name and, optionally, description and members."}
	}
	body := map[string]any{"name": args.Name}
	if args.Description != nil {
		body["description"] = *args.Description
	}
	if len(args.Members) > 0 {
		ids, err := c.memberIDs(args.Members, nil)
		if err != nil {
			return nil, err
		}
		body["agent_ids"] = ids
	}
	var group restGroup
	if err := c.send(http.MethodPost, "/api/v1/groups", body, &group); err != nil {
		return nil, err
	}
	return map[string]any{"group": group.out()}, nil
}

// existingGroup reads the group an action names.
func (c *call) existingGroup(arguments map[string]any) (restGroup, groupSaveArgs, error) {
	args, err := decodeArguments[groupSaveArgs](arguments)
	if err != nil {
		return restGroup{}, args, err
	}
	if args.Group == "" {
		return restGroup{}, args, &toolError{"Name the group in group, by its name or id (colliedesk_groups_list)."}
	}
	groups, err := c.groupList(nil)
	if err != nil {
		return restGroup{}, args, err
	}
	group, err := namedGroup(groups, args.Group)
	return group, args, err
}

func (c *call) changeGroup(group restGroup, change map[string]any) (any, error) {
	c.notFound = "No group with that id in this workspace. List them with colliedesk_groups_list."
	var changed restGroup
	if err := c.send(http.MethodPatch, "/api/v1/groups/"+url.PathEscape(group.ID), change, &changed); err != nil {
		return nil, err
	}
	return map[string]any{"group": changed.out()}, nil
}

func groupEdit(c *call, arguments map[string]any) (any, error) {
	group, args, err := c.existingGroup(arguments)
	if err != nil {
		return nil, err
	}
	if args.Members != nil && len(args.AddMembers)+len(args.RemoveMembers) > 0 {
		return nil, &toolError{"Give members, the whole list, or add_members and remove_members, not both."}
	}
	change := map[string]any{}
	if args.Name != "" {
		change["name"] = args.Name
	}
	if args.Description != nil {
		change["description"] = *args.Description
	}
	if len(change) > 0 {
		change["updated_at"] = group.UpdatedAt
	}
	add, err := c.memberIDs(args.AddMembers, group.Members)
	if err != nil {
		return nil, err
	}
	remove, err := c.memberIDs(args.RemoveMembers, group.Members)
	if err != nil {
		return nil, err
	}
	if args.Members != nil {
		wanted, err := c.memberIDs(args.Members, group.Members)
		if err != nil {
			return nil, err
		}
		for _, member := range group.Members {
			if !slices.Contains(wanted, member.ID) {
				remove = append(remove, member.ID)
			}
		}
		for _, id := range wanted {
			if !slices.ContainsFunc(group.Members, func(member domain.GroupMember) bool { return member.ID == id }) {
				add = append(add, id)
			}
		}
	}
	if len(add) > 0 {
		change["add_agent_ids"] = add
	}
	if len(remove) > 0 {
		change["remove_agent_ids"] = remove
	}
	if len(args.DismissWaiting) > 0 {
		ids := make([]string, 0, len(args.DismissWaiting))
		for _, who := range args.DismissWaiting {
			found := false
			for _, person := range group.Waiting {
				if strings.EqualFold(person.Email, strings.TrimSpace(who)) || strings.EqualFold(person.Name, strings.TrimSpace(who)) {
					ids, found = append(ids, person.ExternalID), true
				}
			}
			if !found {
				return nil, &toolError{fmt.Sprintf("Nobody named %q waits to join %s (colliedesk_groups_list lists them under waiting).", who, group.Name)}
			}
		}
		change["dismiss_waiting"] = ids
	}
	if len(change) == 0 {
		if args.changesPeople() {
			return map[string]any{"group": group.out()}, nil
		}
		return nil, &toolError{"Nothing to change: give name, description, members, add_members, remove_members or dismiss_waiting."}
	}
	return c.changeGroup(group, change)
}

func groupArchive(c *call, arguments map[string]any) (any, error) {
	return setGroupArchived(c, arguments, true)
}

func groupRestore(c *call, arguments map[string]any) (any, error) {
	return setGroupArchived(c, arguments, false)
}

func setGroupArchived(c *call, arguments map[string]any, archived bool) (any, error) {
	group, args, err := c.existingGroup(arguments)
	if err != nil {
		return nil, err
	}
	if args.Name != "" || args.Description != nil || args.changesPeople() {
		return nil, &toolError{"archive and restore take only group. Change its name or people with action edit."}
	}
	if (group.ArchivedAt != nil) == archived {
		return map[string]any{"group": group.out()}, nil
	}
	return c.changeGroup(group, map[string]any{"archived": archived, "updated_at": group.UpdatedAt})
}

func groupDelete(c *call, arguments map[string]any) (any, error) {
	group, args, err := c.existingGroup(arguments)
	if err != nil {
		return nil, err
	}
	if args.Name != "" || args.Description != nil || args.changesPeople() {
		return nil, &toolError{"delete takes only group."}
	}
	c.notFound = "No group with that id in this workspace. List them with colliedesk_groups_list."
	if err := c.send(http.MethodDelete, "/api/v1/groups/"+url.PathEscape(group.ID), nil, nil); err != nil {
		return nil, err
	}
	return map[string]any{"deleted": group.Name}, nil
}
