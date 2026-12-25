package triage

import (
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Input is what the host pipes in, one section each; a section that was not sent or held nothing is nil.
type Input struct {
	Image      *Image
	Containers []Container
	Logs       *LogSummary
	// Sent are the sections the host sent, collected or not.
	Sent map[string]bool
}

// Image is the server's container image. Only the published image keeps its name.
type Image struct {
	Name, Digest string
}

// Container is one row of docker compose ps.
type Container struct {
	Service, State, Health string
	Exit                   int
}

const publishedImage = "ghcr.io/colliedesk/colliedesk"

var (
	imageDigest  = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	services     = []string{"server", "postgres", "migrate", "test-postgres", "mailpit", "caddy"}
	states       = []string{"created", "restarting", "running", "removing", "paused", "exited", "dead"}
	healthStates = []string{"", "starting", "healthy", "unhealthy"}
)

const maxContainers = 20

// Parse reads the sections "## image", "## containers" and "## logs". Everything after "## logs" is
// log: a line in it that looks like a heading is a line of the log.
func Parse(r io.Reader) Input {
	var (
		input   = Input{Sent: map[string]bool{}}
		section string
		logs    tail
		tooLong int
	)
	readLines(r, func(line string) {
		if section != "logs" {
			if heading, ok := strings.CutPrefix(line, "## "); ok {
				section = strings.TrimSpace(heading)
				input.Sent[section] = true
				return
			}
		}
		switch section {
		case "image":
			if image := parseImage(line); image != nil {
				input.Image = image
			}
		case "containers":
			if container, ok := parseContainer(line); ok && len(input.Containers) < maxContainers && !slices.Contains(input.Containers, container) {
				input.Containers = append(input.Containers, container)
			}
		case "logs":
			logs.add(line)
		}
	}, func() {
		if section == "logs" {
			tooLong++
		}
	})
	if len(logs.lines) > 0 || tooLong > 0 {
		summary := summarize(logs, tooLong)
		input.Logs = &summary
	}
	return input
}

// parseImage reads the RepoDigests of docker image inspect.
func parseImage(line string) *Image {
	var references []string
	if json.Unmarshal([]byte(line), &references) != nil {
		return nil
	}
	image := &Image{Name: "custom image"}
	for _, reference := range references {
		name, digest, ok := strings.Cut(reference, "@")
		if !ok || !imageDigest.MatchString(digest) {
			continue
		}
		if name == publishedImage {
			return &Image{Name: publishedImage, Digest: digest}
		}
		if image.Digest == "" {
			image.Digest = digest
		}
	}
	return image
}

// parseContainer reads "service state health exit-code", where health is empty without a healthcheck.
func parseContainer(line string) (Container, bool) {
	parts := strings.Split(line, " ")
	if len(parts) != 4 || !slices.Contains(states, parts[1]) || !slices.Contains(healthStates, parts[2]) {
		return Container{}, false
	}
	exit, err := strconv.Atoi(parts[3])
	if err != nil || exit < 0 || exit > 255 {
		return Container{}, false
	}
	service := parts[0]
	if !slices.Contains(services, service) {
		service = "(other service)"
	}
	return Container{Service: service, State: parts[1], Health: parts[2], Exit: exit}, true
}
