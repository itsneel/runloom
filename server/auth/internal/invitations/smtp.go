package invitations

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"net"
	"net/smtp"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/itsneel/runloom/auth/internal/access"
)

func (c Config) Send(ctx context.Context, invite access.TeamInvitation) error {
	if !plainAddress(invite.Email) {
		return fmt.Errorf("invalid invitation address")
	}
	_, domain, _ := strings.Cut(invite.Email, "@")
	if len(c.AllowedDomains) > 0 && !slices.Contains(c.AllowedDomains, strings.ToLower(domain)) {
		return fmt.Errorf("recipient domain is outside SMTP policy")
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	if c.PrepareAccount != nil {
		if err := c.PrepareAccount(ctx, invite.Email); err != nil {
			return err
		}
	}
	conn, err := (&net.Dialer{}).DialContext(
		ctx,
		"tcp",
		net.JoinHostPort(c.Host, strconv.Itoa(c.Port)),
	)
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	tlsConfig := &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12}
	var transport net.Conn = conn
	if c.TLS == "tls" {
		transport = tls.Client(conn, tlsConfig)
	}
	client, err := smtp.NewClient(transport, c.Host)
	if err != nil {
		return err
	}
	defer client.Close()
	if c.TLS == "starttls" {
		if err = client.StartTLS(tlsConfig); err != nil {
			return err
		}
	}
	if c.Username != "" {
		secret, err := os.ReadFile(c.PasswordFile)
		if err != nil {
			return err
		}
		password := strings.TrimSpace(string(secret))
		if password == "" {
			return fmt.Errorf("empty SMTP password")
		}
		if err = client.Auth(smtp.PlainAuth("", c.Username, password, c.Host)); err != nil {
			return err
		}
	}
	if err = client.Mail(c.From); err != nil {
		return err
	}
	if err = client.Rcpt(invite.Email); err != nil {
		return err
	}
	writer, err := client.Data()
	if err != nil {
		return err
	}
	body := fmt.Sprintf(
		"You have been added to the %s team in %s. Sign in to Runloom Studio with %s "+
			"to open your workspace.",
		invite.TeamName,
		invite.OrgName,
		invite.Email,
	)
	if c.PrepareAccount != nil {
		body += "\n\nFirst time signing in? Choose Forgot password on the sign-in page " +
			"and use this email address to set your password."
	}
	if c.StudioURL != "" {
		body += "\n\nOpen Runloom Studio: " + strings.TrimRight(c.StudioURL, "/") + "/"
	}
	_, fromDomain, _ := strings.Cut(c.From, "@")
	// Keep the Message-ID stable if SMTP accepted DATA before a crash or lost acknowledgement.
	_, err = fmt.Fprintf(
		writer,
		"From: %s\r\n"+
			"To: %s\r\n"+
			"Subject: Runloom team invitation\r\n"+
			"Message-ID: <%s@%s>\r\n"+
			"Date: %s\r\n"+
			"MIME-Version: 1.0\r\n"+
			"Content-Type: text/plain; charset=utf-8\r\n"+
			"Content-Transfer-Encoding: base64\r\n"+
			"\r\n",
		c.From,
		invite.Email,
		invite.ID,
		fromDomain,
		time.Now().UTC().Format(time.RFC1123Z),
	)
	if err != nil {
		return err
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(body))
	for len(encoded) > 0 {
		n := min(76, len(encoded))
		if _, err = fmt.Fprint(writer, encoded[:n], "\r\n"); err != nil {
			return err
		}
		encoded = encoded[n:]
	}
	return writer.Close()
}
