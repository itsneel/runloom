package dbnode

import (
	"crypto/tls"
	"crypto/x509"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHostedSupabaseTrustWithoutUploadedCA(t *testing.T) {
	root, err := parseRootCA(string(supabaseRootPEM))
	require.NoError(t, err)
	require.Equal(t, "Supabase Root 2021 CA", root.Subject.CommonName)
	for _, tc := range []struct {
		host    string
		trusted bool
	}{
		{"db.project.supabase.co", true},
		{"aws-0-eu-central-1.pooler.supabase.com", true},
		{"DB.PROJECT.SUPABASE.CO.", true},
		{"db.project.supabase.co.example.com", false},
		{"examplepooler.supabase.com", false},
		{"db.example.com", false},
	} {
		t.Run(tc.host, func(t *testing.T) {
			initial := x509.NewCertPool()
			config := &tls.Config{ServerName: tc.host, RootCAs: initial}
			require.NoError(t, configurePostgresTrust(Connection{Host: tc.host}, config))
			_, err := root.Verify(x509.VerifyOptions{Roots: config.RootCAs})
			require.Equal(t, tc.trusted, err == nil)
			require.False(t, config.InsecureSkipVerify)
			require.Equal(t, tc.host, config.ServerName)
			_, err = root.Verify(x509.VerifyOptions{Roots: initial})
			require.Error(t, err)
		})
	}
}

func TestConnectionRejectsInvalidCustomAuthority(t *testing.T) {
	for _, text := range []string{
		"not a certificate",
		string(supabaseRootPEM) + "-----BEGIN PRIVATE KEY-----",
		strings.Repeat("x", 16385),
	} {
		_, err := parseRootCA(text)
		require.ErrorContains(t, err, "one public PEM-encoded CA")
		require.NotContains(t, err.Error(), text)
	}
}
