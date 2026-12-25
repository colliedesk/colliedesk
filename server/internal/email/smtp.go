package email

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/colliedesk/colliedesk/server/internal/configerr"
)

// SMTPTimeout bounds one send to the relay, after SMTPDialTimeout to reach it.
const (
	SMTPTimeout     = 60 * time.Second
	SMTPDialTimeout = 15 * time.Second
)

// SMTPConfig is the outbound relay. Host empty means outbound email is disabled.
type SMTPConfig struct {
	Host     string
	Port     int
	Username string
	Password string
	StartTLS bool
}

// Configured reports whether an SMTP relay is set.
func (c SMTPConfig) Configured() bool { return c.Host != "" }

// SMTPConfigFromEnv reads SMTP_HOST, SMTP_PORT (587), SMTP_USERNAME, SMTP_PASSWORD and SMTP_STARTTLS (true).
func SMTPConfigFromEnv(getenv func(string) string) (SMTPConfig, error) {
	config := SMTPConfig{Host: strings.TrimSpace(getenv("SMTP_HOST")), Port: 587, Username: getenv("SMTP_USERNAME"),
		Password: getenv("SMTP_PASSWORD"), StartTLS: true}
	if value := getenv("SMTP_PORT"); value != "" {
		port, err := strconv.Atoi(value)
		if err != nil || port < 1 || port > 65535 {
			return SMTPConfig{}, configerr.Say("smtp_port_invalid", configerr.Params{"value": value})
		}
		if port == 465 {
			return SMTPConfig{}, configerr.Say("smtp_port_implicit_tls", nil)
		}
		config.Port = port
	}
	if value := getenv("SMTP_STARTTLS"); value != "" {
		enabled, err := strconv.ParseBool(value)
		if err != nil {
			return SMTPConfig{}, configerr.Say("smtp_starttls_invalid", configerr.Params{"value": value})
		}
		config.StartTLS = enabled
	}
	return config, nil
}

// SMTPSender delivers composed messages through the configured relay.
type SMTPSender struct {
	Config SMTPConfig
}

// ErrRefused marks an answer to the recipient or to the message itself: with a 5xx the relay will not take
// this message for this address. A 5xx to the greeting, the login or the sender says nothing about them.
var ErrRefused = errors.New("the relay refused the message")

// Refused marks err as ErrRefused; IsPermanent still reads the reply in err.
func Refused(err error) error { return refusal{err} }

type refusal struct{ error }

func (r refusal) Is(target error) bool { return target == ErrRefused }
func (r refusal) Unwrap() error        { return r.error }

// IsRefusal reports a 5xx answer to the recipient or the message.
func IsRefusal(err error) bool { return errors.Is(err, ErrRefused) && IsPermanent(err) }

// PlainAddress is whether value is one address and nothing else, as mail can be sent to it.
func PlainAddress(value string) bool {
	parsed, err := mail.ParseAddress(value)
	return err == nil && parsed.Name == "" && parsed.Address == value && len(value) <= 254 && !strings.ContainsAny(value, "\r\n<>")
}

// ErrOutcomeUnknown marks a failed send whose message may still reach its recipient: it failed after the
// message started to go to the relay. A secret in that message must keep working.
var ErrOutcomeUnknown = errors.New("the relay may have the message")

// OutcomeUnknown marks err as ErrOutcomeUnknown; IsPermanent still reads the reply in err.
func OutcomeUnknown(err error) error { return unknownOutcome{err} }

type unknownOutcome struct{ error }

func (u unknownOutcome) Is(target error) bool { return target == ErrOutcomeUnknown }
func (u unknownOutcome) Unwrap() error        { return u.error }

// Send delivers one message to every address in to; a refused recipient fails the send. Errors keep
// the server reply so IsPermanent can classify them.
func (s SMTPSender) Send(ctx context.Context, from string, to []string, message []byte) error {
	_, err := s.send(ctx, from, to, nil, message)
	return err
}

// RefusedCopy is a copied address the relay would not accept, with its reply.
type RefusedCopy struct {
	Address string
	Reason  string
}

// SendCopying delivers a reply to its contact and the addresses copied on it. A refused contact fails
// the send like Send; a refused copy is skipped and returned, so one bad Cc address never keeps the
// reply from the customer. Retrying would send the customer a second copy, so a copy refused for a
// temporary reason is skipped too.
func (s SMTPSender) SendCopying(ctx context.Context, from, to string, copies []string, message []byte) ([]RefusedCopy, error) {
	return s.send(ctx, from, []string{to}, copies, message)
}

// connect reaches the relay and signs in: dial, greeting, EHLO as helo, STARTTLS and AUTH. It sends
// no message. The caller closes the client; on an error it is already closed. stage names the step
// that failed: connect, greeting, starttls or auth.
func (s SMTPSender) connect(ctx context.Context, helo string) (client *smtp.Client, stage string, err error) {
	address := net.JoinHostPort(s.Config.Host, strconv.Itoa(s.Config.Port))
	dialer := net.Dialer{Timeout: SMTPDialTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, "connect", fmt.Errorf("connect %s: %w", address, err)
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(SMTPTimeout)
	}
	if err := conn.SetDeadline(deadline); err != nil {
		_ = conn.Close()
		return nil, "connect", fmt.Errorf("set SMTP deadline: %w", err)
	}
	opened, err := smtp.NewClient(conn, s.Config.Host)
	if err != nil {
		_ = conn.Close()
		return nil, "greeting", fmt.Errorf("SMTP greeting: %w", err)
	}
	defer func() {
		if err != nil {
			_ = opened.Close()
		}
	}()
	if err := opened.Hello(helo); err != nil {
		return nil, "greeting", fmt.Errorf("SMTP EHLO: %w", err)
	}
	if s.Config.StartTLS {
		if supported, _ := opened.Extension("STARTTLS"); !supported {
			return nil, "starttls", fmt.Errorf("SMTP server %s does not offer STARTTLS", address)
		}
		if err := opened.StartTLS(&tls.Config{ServerName: s.Config.Host, MinVersion: tls.VersionTLS12}); err != nil {
			return nil, "starttls", fmt.Errorf("SMTP STARTTLS: %w", err)
		}
	}
	if s.Config.Username != "" {
		if err := opened.Auth(smtp.PlainAuth("", s.Config.Username, s.Config.Password, s.Config.Host)); err != nil {
			return nil, "auth", fmt.Errorf("SMTP AUTH: %w", err)
		}
	}
	return opened, "", nil
}

// ProbeError is the step of a probe that failed and the relay's reply code, 0 when it gave none. Reason
// then says why, in one of three fixed phrases or not at all.
type ProbeError struct {
	Stage  string // connect, greeting, starttls or auth
	Code   int
	Reason string // "no such host", "connection refused", "no answer" or ""
}

func unanswered(err error) string {
	var lookup *net.DNSError
	var timeout net.Error
	switch {
	case errors.As(err, &lookup) && lookup.IsNotFound:
		return "no such host"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection refused"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &timeout) && timeout.Timeout():
		return "no answer"
	}
	return ""
}

func (e *ProbeError) Error() string {
	if e.Code == 0 {
		return "SMTP " + e.Stage + " failed"
	}
	return fmt.Sprintf("SMTP %s failed with reply %d", e.Stage, e.Code)
}

// Probe reaches the relay, greets it as helo, signs in and quits without sending any message. A failure is a
// *ProbeError, which holds no text from the relay or the network: it can be published.
func (s SMTPSender) Probe(ctx context.Context, helo string) error {
	client, stage, err := s.connect(ctx, helo)
	if err != nil {
		failed := &ProbeError{Stage: stage}
		var reply *textproto.Error
		if errors.As(err, &reply) {
			failed.Code = reply.Code
		} else {
			failed.Reason = unanswered(err)
		}
		return failed
	}
	// The relay accepted everything that was asked of it: a QUIT it fumbles changes nothing.
	if err := client.Quit(); err != nil {
		_ = client.Close()
	}
	return nil
}

func (s SMTPSender) send(ctx context.Context, from string, to, copies []string, message []byte) (refused []RefusedCopy, err error) {
	client, _, err := s.connect(ctx, Domain(from))
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := client.Close(); err == nil && closeErr != nil && !errors.Is(closeErr, net.ErrClosed) {
			err = OutcomeUnknown(fmt.Errorf("close SMTP connection: %w", closeErr))
		}
	}()
	if err := client.Mail(from); err != nil {
		return nil, fmt.Errorf("SMTP MAIL FROM: %w", err)
	}
	for _, recipient := range to {
		if err := client.Rcpt(recipient); err != nil {
			return nil, Refused(fmt.Errorf("SMTP RCPT TO: %w", err))
		}
	}
	for _, recipient := range copies {
		if err := client.Rcpt(recipient); err != nil {
			refused = append(refused, RefusedCopy{Address: recipient, Reason: err.Error()})
		}
	}
	writer, err := client.Data()
	if err != nil {
		return nil, Refused(fmt.Errorf("SMTP DATA: %w", err))
	}
	if _, err := writer.Write(message); err != nil {
		return nil, OutcomeUnknown(fmt.Errorf("SMTP write: %w", err))
	}
	if err := writer.Close(); err != nil {
		err = fmt.Errorf("SMTP end of data: %w", err)
		// A reply is an answer: the relay did not take the message. Without one it may have.
		var reply *textproto.Error
		if errors.As(err, &reply) {
			return nil, Refused(err)
		}
		return nil, OutcomeUnknown(err)
	}
	if err := client.Quit(); err != nil {
		return refused, OutcomeUnknown(err)
	}
	return refused, nil
}

// IsPermanent reports a 5xx SMTP reply: retrying the same message will not help.
func IsPermanent(err error) bool {
	var reply *textproto.Error
	return errors.As(err, &reply) && reply.Code >= 500
}
