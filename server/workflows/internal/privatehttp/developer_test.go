package privatehttp

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDeveloperHTTP(t *testing.T) {
	t.Setenv("RUNLOOM_DEVELOPER_MODE", "false")
	t.Setenv(
		"RUNLOOM_DEVELOPER_HTTP_ADDRESSES",
		`["192.168.1.10:8080","169.254.169.254:80","8.8.8.8:80","[fd00:ec2::254]:80"]`,
	)
	for raw, expected := range map[string]string{
		"http://localhost:9090/test":      "127.0.0.1:9090",
		"http://127.0.0.1:8100/":          "127.0.0.1:8100",
		"http://[::1]:9020/":              "[::1]:9020",
		"http://192.168.1.10:8080/a":      "192.168.1.10:8080",
		"http://192.168.1.10:8081/":       "",
		"http://192.168.1.20:8080/":       "",
		"http://localhost.evil.test:80/":  "",
		"http://localhost/":               "",
		"http://localhost:0/":             "",
		"http://localhost:65536/":         "",
		"http://user@localhost:8080/":     "",
		"http://localhost:8080/#frag":     "",
		"http://169.254.169.254:80/":      "",
		"http://[fd00:ec2::254]:80/":      "",
		"http://8.8.8.8:80/":              "",
		"http://[::ffff:127.0.0.1]:9090/": "",
	} {
		u, err := url.Parse(raw)
		require.NoError(t, err)
		t.Setenv("RUNLOOM_DEVELOPER_MODE", "false")
		_, ok := DeveloperHTTP(u)
		require.False(t, ok, raw)
		t.Setenv("RUNLOOM_DEVELOPER_MODE", "true")
		got, ok := DeveloperHTTP(u)
		require.Equal(t, expected != "", ok, raw)
		require.Equal(t, expected, got, raw)
	}
}
