package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net"
	"net/smtp"
	"strings"
	"time"
)

// Final ready to send email format
type EmailMessage struct {
	From    string
	To      string
	Subject string
	Body    string
}

// Contract for SMTP
type EmailSender interface {
	Send(ctx context.Context, msg EmailMessage) error
}

// JSON for an email node
type emailStepConfig struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

// Connection setting for SMTP sender
type SMTPSender struct {
	Host     string
	Port     string
	Username string
	Password string
}

type LogEmailSender struct{}

func hasCRLF(s string) bool {
	return strings.ContainsAny(s, "\r\n")
}

// Send an RFC style email message
func (s *SMTPSender) Send(ctx context.Context, msg EmailMessage) error {

	if hasCRLF(msg.From) || hasCRLF(msg.To) || hasCRLF(msg.Subject) {
		return fmt.Errorf("smtp send: invalid header characters")
	}
	// build target address (addr), format RFC style email message
	addr := net.JoinHostPort(s.Host, s.Port)
	raw := []byte(
		"From: " + msg.From + "\r\n" +
			"To: " + msg.To + "\r\n" +
			"Subject: " + msg.Subject + "\r\n" + "\r\n" +
			msg.Body + "\r\n",
	)

	dialer := net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("smtp dial %s: %w", addr, err)
	}
	_ = conn.Close()
	var auth smtp.Auth
	if s.Username != "" {
		auth = smtp.PlainAuth("", s.Username, s.Password, s.Host)
	}

	sendErrCh := make(chan error, 1)
	go func() {
		sendErrCh <- smtp.SendMail(addr, auth, msg.From, []string{msg.To}, raw)
	}()

	select {
	case <-ctx.Done():
		return fmt.Errorf("smtp send canceled: %w", ctx.Err())
	case err := <-sendErrCh:
		if err != nil {
			return fmt.Errorf("smtp sendmain: %w", err)
		}
		return nil
	}
}

func (l *LogEmailSender) Send(_ context.Context, msg EmailMessage) error {
	log.Printf("[email log] from=%s to=%s subject=%q body=%q", msg.From, msg.To, msg.Subject, msg.Body)
	return nil
}

// Convert raw config into Go struct
func renderEmail(cfgRaw, payloadRaw json.RawMessage) (EmailMessage, error) {

	var confg emailStepConfig
	if err := json.Unmarshal(cfgRaw, &confg); err != nil {
		return EmailMessage{}, fmt.Errorf("render email, unmarshal: %w", err)
	}

	var data map[string]any
	if len(payloadRaw) > 0 {
		_ = json.Unmarshal(payloadRaw, &data)
	}

	// check if config or payload provides recipient
	to := strings.TrimSpace(confg.To)
	if to == "" && data != nil {
		if v, ok := data["email"].(string); ok {
			to = strings.TrimSpace(v)
		}
	}

	if to == "" {
		return EmailMessage{}, fmt.Errorf("render email, missing recipient email")
	}

	// check if there's sender address
	if strings.TrimSpace(confg.From) == "" {
		return EmailMessage{}, fmt.Errorf("render email, missing from address")
	}

	subj, err := renderTemplate("subject", confg.Subject, data)
	if err != nil {
		return EmailMessage{}, err
	}

	body, err := renderTemplate("body", confg.Body, data)
	if err != nil {
		return EmailMessage{}, err
	}

	return EmailMessage{
		From:    confg.From,
		To:      to,
		Subject: subj,
		Body:    body,
	}, nil

}

func renderTemplate(name, raw string, data any) (string, error) {
	tmpl, err := template.New(name).Option("missingkey=error").Parse(raw)
	if err != nil {
		return "", fmt.Errorf("render template, parse %s template: %w", name, err)
	}

	var buf bytes.Buffer

	// replace template syntax with payload values
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("render template %s: %w", name, err)
	}

	return buf.String(), nil
}
