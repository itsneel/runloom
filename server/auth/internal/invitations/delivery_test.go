package invitations

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/mail"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/auth/internal/access"
)

func TestInvitationDeliveryAndRetry(t *testing.T) {
	ctx := t.Context()
	repo, err := access.Open(ctx, "file", "", "", t.TempDir())
	require.NoError(t, err)
	defer repo.Close(context.Background())
	d := access.Directory{Repo: repo}
	invite := access.TeamInvitation{
		ID:       "unique",
		Org:      "org",
		Team:     "team",
		OrgName:  "Example",
		TeamName: "Design",
		Email:    "member@example.test",
	}
	require.NoError(t, d.Update(ctx, func(s *access.State) error {
		s.TeamInvitations = map[string]access.TeamInvitation{invite.ID: invite}
		return nil
	}))
	_, err = dispatch(
		ctx,
		repo,
		func(context.Context, access.TeamInvitation) error {
			return errors.New("SMTP unavailable")
		},
	)
	require.Error(t, err)
	s, _, err := repo.ReadOwned(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, s.TeamInvitations["unique"].Attempts)
	more, err := dispatch(ctx, repo, nil)
	require.NoError(t, err)
	require.False(t, more)
	require.NoError(t, d.Update(ctx, func(s *access.State) error {
		i := s.TeamInvitations["unique"]
		i.NextAttempt = time.Time{}
		s.TeamInvitations["unique"] = i
		return nil
	}))
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer listener.Close()
	captured := make(chan []byte, 1)
	go func() {
		conn, e := listener.Accept()
		if e != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		r := textproto.NewReader(bufio.NewReader(conn))
		fmt.Fprint(conn, "220 test ESMTP\r\n")
		for {
			line, e := r.ReadLine()
			if e != nil {
				return
			}
			if line == "DATA" {
				fmt.Fprint(conn, "354 continue\r\n")
				b, e := r.ReadDotBytes()
				if e == nil {
					captured <- b
				}
				fmt.Fprint(conn, "250 accepted\r\n")
				return
			}
			fmt.Fprint(conn, "250 OK\r\n")
		}
	}()
	var prepared string
	config := Config{
		PrepareAccount: func(_ context.Context, email string) error {
			prepared = email
			return nil
		},
		Host:      "127.0.0.1",
		Port:      listener.Addr().(*net.TCPAddr).Port,
		TLS:       "none",
		From:      "studio@example.test",
		StudioURL: "https://studio.example.test",
	}
	more, err = dispatch(ctx, repo, config.Send)
	require.NoError(t, err)
	require.True(t, more)
	msg, err := mail.ReadMessage(strings.NewReader(string(<-captured)))
	require.NoError(t, err)
	require.Equal(t, invite.Email, msg.Header.Get("To"))
	require.Equal(t, "<unique@example.test>", msg.Header.Get("Message-ID"))
	b, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, msg.Body))
	require.NoError(t, err)
	require.Contains(t, string(b), "Design team in Example")
	require.Contains(t, string(b), config.StudioURL)
	require.Equal(t, invite.Email, prepared)
	require.Contains(t, string(b), "Forgot password")
	more, err = dispatch(ctx, repo, nil)
	require.NoError(t, err)
	require.False(t, more)
}

func TestInvitationDomainCheckPrecedesAccountCreation(t *testing.T) {
	config := Config{
		AllowedDomains: []string{"example.org"},
		PrepareAccount: func(_ context.Context, _ string) error {
			t.Fatal("attempted account creation outside the allowed domain")
			return nil
		},
	}
	err := config.Send(t.Context(), access.TeamInvitation{Email: "another@example.net"})
	require.ErrorContains(t, err, "domain")
}
