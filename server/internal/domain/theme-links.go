package domain

import (
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The most links a help center shows in its header (after Home and Solutions) and in its footer.
const (
	MaxThemeHeaderLinks = 5
	MaxThemeFooterLinks = 10
)

// ThemeLink is a link an admin adds to the help center's header or footer: a label shown as written
// in every language and an absolute https address.
type ThemeLink struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// ThemeSocial holds one https address per social network, shown as icons in the footer in the order of
// SocialNetworks; nil is no icon.
type ThemeSocial struct {
	X         *string `json:"x"`
	LinkedIn  *string `json:"linkedin"`
	Facebook  *string `json:"facebook"`
	YouTube   *string `json:"youtube"`
	GitHub    *string `json:"github"`
	Instagram *string `json:"instagram"`
}

// SocialNetwork is a network a help center may link to: its key in social_links, its name and the
// hosts its addresses are on (a subdomain of one, such as www., counts).
type SocialNetwork struct {
	Key, Name string
	Hosts     []string
}

// SocialNetworks are the networks of ThemeSocial, in the order the footer shows their icons.
var SocialNetworks = []SocialNetwork{
	{"x", "X", []string{"x.com", "twitter.com"}},
	{"linkedin", "LinkedIn", []string{"linkedin.com"}},
	{"facebook", "Facebook", []string{"facebook.com", "fb.com"}},
	{"youtube", "YouTube", []string{"youtube.com", "youtu.be"}},
	{"github", "GitHub", []string{"github.com"}},
	{"instagram", "Instagram", []string{"instagram.com"}},
}

// ThemeLinksOrNone is links, or an empty list for nil, so a theme always answers and stores a list.
func ThemeLinksOrNone(links []ThemeLink) []ThemeLink {
	if links == nil {
		return []ThemeLink{}
	}
	return links
}

// Field is the address of network key ("x", "linkedin" ...) in social, nil for an unknown key.
func (social *ThemeSocial) Field(key string) **string {
	switch key {
	case "x":
		return &social.X
	case "linkedin":
		return &social.LinkedIn
	case "facebook":
		return &social.Facebook
	case "youtube":
		return &social.YouTube
	case "github":
		return &social.GitHub
	case "instagram":
		return &social.Instagram
	}
	return nil
}

// Empty is true when no network has an address.
func (social ThemeSocial) Empty() bool {
	for _, network := range SocialNetworks {
		if *social.Field(network.Key) != nil {
			return false
		}
	}
	return true
}

// SocialNetworkOf is the network whose host the address is on, false when none: an https address,
// such as an import finds, is sorted with it.
func SocialNetworkOf(address string) (SocialNetwork, bool) {
	parsed, err := url.Parse(address)
	if err != nil {
		return SocialNetwork{}, false
	}
	host := strings.ToLower(parsed.Hostname())
	for _, network := range SocialNetworks {
		if onHosts(host, network.Hosts) {
			return network, true
		}
	}
	return SocialNetwork{}, false
}

func onHosts(host string, hosts []string) bool {
	for _, want := range hosts {
		if host == want || strings.HasSuffix(host, "."+want) {
			return true
		}
	}
	return false
}

// CheckThemeLabel is why a label of a tab or link cannot be saved, "" when it can: 1 to 40 characters
// once trimmed, no control characters.
func CheckThemeLabel(label string) string {
	if label == "" || utf8.RuneCountInString(label) > MaxThemeLabel || strings.IndexFunc(label, unicode.IsControl) >= 0 {
		return "A label holds 1 to 40 characters, with no control characters."
	}
	return ""
}

// CheckThemeLinkURL is why a header or footer link's address cannot be saved, "" when it can: an
// absolute https address with a host name and no user name.
func CheckThemeLinkURL(address string) string {
	if address == "" {
		return "Send an absolute https address."
	}
	return checkThemeURL(address, "https")
}

// cleanThemeLinks trims the header, footer and social links and records a message per bad field:
// header_links or footer_links for too many, header_links.2.label and header_links.2.url for one link,
// social_links.x for one network. A link is never dropped quietly: an empty label is an error.
func cleanThemeLinks(theme *HelpCenterTheme, fields map[string]string) {
	theme.HeaderLinks = cleanLinkList("header_links", theme.HeaderLinks, MaxThemeHeaderLinks, fields)
	theme.FooterLinks = cleanLinkList("footer_links", theme.FooterLinks, MaxThemeFooterLinks, fields)
	for _, network := range SocialNetworks {
		value := theme.SocialLinks.Field(network.Key)
		if *value == nil {
			continue
		}
		trimmed := strings.TrimSpace(**value)
		if trimmed == "" {
			*value = nil
			continue
		}
		name := "social_links." + network.Key
		if problem := checkThemeURL(trimmed, "https"); problem != "" {
			fields[name] = problem
			continue
		}
		if parsed, _ := url.Parse(trimmed); !onHosts(strings.ToLower(parsed.Hostname()), network.Hosts) {
			fields[name] = socialHostMessage(network)
			continue
		}
		*value = &trimmed
	}
}

func cleanLinkList(name string, links []ThemeLink, most int, fields map[string]string) []ThemeLink {
	if len(links) > most {
		fields[name] = "At most " + strconv.Itoa(most) + " links; remove " + strconv.Itoa(len(links)-most) + "."
		return nil
	}
	cleaned := make([]ThemeLink, 0, len(links))
	for index, link := range links {
		at := name + "." + strconv.Itoa(index) + "."
		link.Label, link.URL = strings.TrimSpace(link.Label), strings.TrimSpace(link.URL)
		if problem := CheckThemeLabel(link.Label); problem != "" {
			fields[at+"label"] = problem
		}
		if problem := CheckThemeLinkURL(link.URL); problem != "" {
			fields[at+"url"] = problem
		}
		cleaned = append(cleaned, link)
	}
	return cleaned
}

// socialHostMessage says where an address of the network is, such as "An X address is on x.com or
// twitter.com."
func socialHostMessage(network SocialNetwork) string {
	article := "A"
	// X reads "ex".
	if strings.ContainsRune("AEIOUX", rune(network.Name[0])) {
		article = "An"
	}
	hosts := network.Hosts[0]
	if len(network.Hosts) > 1 {
		hosts = strings.Join(network.Hosts[:len(network.Hosts)-1], ", ") + " or " + network.Hosts[len(network.Hosts)-1]
	}
	return article + " " + network.Name + " address is on " + hosts + "."
}
