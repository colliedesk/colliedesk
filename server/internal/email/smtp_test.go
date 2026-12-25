package email_test

import (
	"bufio"
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/email"
)

// fakeRelay is a relay that answers the commands of one probe. replies maps a command verb to the line
// it answers with; a verb it does not name gets 250. extensions are offered on EHLO.
type fakeRelay struct {
	greeting   string
	extensions []string
	replies    map[string]string

	mu       sync.Mutex
	commands []string
	helo     string
}

func (f *fakeRelay) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.commands...)
}

// start listens on 127.0.0.1, where Go lets PLAIN auth run without TLS, and returns the config for it.
func (f *fakeRelay) start(t *testing.T) email.SMTPConfig {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		greeting := f.greeting
		if greeting == "" {
			greeting = "220 relay ready"
		}
		_, _ = conn.Write([]byte(greeting + "\r\n"))
		reader := bufio.NewReader(conn)
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			verb, argument, _ := strings.Cut(line, " ")
			verb = strings.ToUpper(verb)
			f.mu.Lock()
			if verb == "EHLO" {
				f.helo = argument
			}
			f.commands = append(f.commands, verb)
			f.mu.Unlock()
			reply, ok := f.replies[verb]
			switch {
			case ok:
			case verb == "EHLO":
				lines := append([]string{"relay"}, f.extensions...)
				for i, extension := range lines {
					separator := "-"
					if i == len(lines)-1 {
						separator = " "
					}
					lines[i] = "250" + separator + extension
				}
				reply = strings.Join(lines, "\r\n")
			case verb == "AUTH":
				reply = "235 ok"
			case verb == "QUIT":
				reply = "221 bye"
			default:
				reply = "250 ok"
			}
			_, _ = conn.Write([]byte(reply + "\r\n"))
			if verb == "QUIT" {
				return
			}
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		<-done
	})
	host, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	number, err := strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}
	return email.SMTPConfig{Host: host, Port: number}
}

func probeContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestProbeSendsNoMessage(t *testing.T) {
	relay := &fakeRelay{extensions: []string{"AUTH PLAIN"}}
	config := relay.start(t)
	config.Username, config.Password = "agent", "secret"
	if err := (email.SMTPSender{Config: config}).Probe(probeContext(t), "mail.example.com"); err != nil {
		t.Fatalf("probe: %v", err)
	}
	if got, want := strings.Join(relay.seen(), " "), "EHLO AUTH QUIT"; got != want {
		t.Errorf("relay heard %q, want %q", got, want)
	}
	// A relay may refuse a name it does not know, so the probe greets as the mail does.
	if relay.helo != "mail.example.com" {
		t.Errorf("greeted as %q", relay.helo)
	}
}

func TestProbeNamesTheStageThatFailed(t *testing.T) {
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedPort := closed.Addr().(*net.TCPAddr).Port
	_ = closed.Close()

	for name, test := range map[string]struct {
		config func(t *testing.T) email.SMTPConfig
		stage  string
		code   int
		reason string
	}{
		"nothing listens": {
			config: func(*testing.T) email.SMTPConfig { return email.SMTPConfig{Host: "127.0.0.1", Port: closedPort} },
			stage:  "connect", reason: "connection refused",
		},
		"the name does not exist": {
			config: func(*testing.T) email.SMTPConfig { return email.SMTPConfig{Host: "relay.invalid", Port: 25} },
			stage:  "connect", reason: "no such host",
		},
		"the relay says nothing": {
			config: func(t *testing.T) email.SMTPConfig {
				// The connection is accepted by the system and never answered.
				silent, err := net.Listen("tcp", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = silent.Close() })
				return email.SMTPConfig{Host: "127.0.0.1", Port: silent.Addr().(*net.TCPAddr).Port}
			},
			stage: "greeting", reason: "no answer",
		},
		"the greeting refuses": {
			config: func(t *testing.T) email.SMTPConfig { return (&fakeRelay{greeting: "554 go away"}).start(t) },
			stage:  "greeting", code: 554,
		},
		"EHLO and HELO refused": {
			config: func(t *testing.T) email.SMTPConfig {
				return (&fakeRelay{replies: map[string]string{"EHLO": "550 no", "HELO": "550 no"}}).start(t)
			},
			stage: "greeting", code: 550,
		},
		"STARTTLS is not offered": {
			config: func(t *testing.T) email.SMTPConfig {
				config := (&fakeRelay{}).start(t)
				config.StartTLS = true
				return config
			},
			stage: "starttls",
		},
		"STARTTLS is refused": {
			config: func(t *testing.T) email.SMTPConfig {
				config := (&fakeRelay{extensions: []string{"STARTTLS"}, replies: map[string]string{"STARTTLS": "454 not now"}}).start(t)
				config.StartTLS = true
				return config
			},
			stage: "starttls", code: 454,
		},
		"the password is wrong": {
			config: func(t *testing.T) email.SMTPConfig {
				config := (&fakeRelay{extensions: []string{"AUTH PLAIN"}, replies: map[string]string{"AUTH": "535 5.7.8 bad credentials"}}).start(t)
				config.Username, config.Password = "agent", "wrong"
				return config
			},
			stage: "auth", code: 535,
		},
	} {
		t.Run(name, func(t *testing.T) {
			err := (email.SMTPSender{Config: test.config(t)}).Probe(probeContext(t), "localhost")
			var probe *email.ProbeError
			if !errors.As(err, &probe) {
				t.Fatalf("probe error = %v, want a ProbeError", err)
			}
			if probe.Stage != test.stage || probe.Code != test.code || probe.Reason != test.reason {
				t.Errorf("probe failed at %q code %d (%q), want %q code %d (%q)", probe.Stage, probe.Code, probe.Reason, test.stage, test.code, test.reason)
			}
		})
	}
}

// Only a 5xx answer to the recipient or the message says the message itself was refused: a relay that
// turns down the login or the sender says nothing about it.
func TestOnlyARefusedRecipientOrMessageIsARefusal(t *testing.T) {
	for verb, want := range map[string]bool{"AUTH": false, "MAIL": false, "RCPT": true, "DATA": true} {
		relay := &fakeRelay{extensions: []string{"AUTH PLAIN"}, replies: map[string]string{verb: "550 no"}}
		config := relay.start(t)
		config.Username, config.Password = "agent", "secret"
		err := email.SMTPSender{Config: config}.Send(probeContext(t), "noreply@mail.example.com", []string{"a@x.example.com"}, []byte("Subject: x\r\n\r\nx"))
		if err == nil || email.IsRefusal(err) != want || !email.IsPermanent(err) {
			t.Errorf("%s 550: err=%v refusal=%v, want %v", verb, err, email.IsRefusal(err), want)
		}
	}
}
