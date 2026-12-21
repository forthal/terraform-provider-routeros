// Package channel resolves the newest RouterOS 7 version of MikroTik's
// release channels, for tools/testenv and tools/ci.
package channel

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
)

// BaseURL is where MikroTik publishes NEWESTa7.<channel>.
const BaseURL = "https://upgrade.mikrotik.com/routeros"

// All channels, in the order they are printed.
var All = []string{"long-term", "stable", "testing", "development"}

var reVersion = regexp.MustCompile(`^\d+\.\d+(\.\d+)?([a-z]+\d+)?$`)

// ValidVersion reports whether v looks like a RouterOS version, such as
// 7.25.3 or 7.26rc2.
func ValidVersion(v string) bool { return reVersion.MatchString(v) }

// Newest returns the newest version in a channel, read from
// <base>/NEWESTa7.<channel>, which holds "<version> <unix time>".
func Newest(ctx context.Context, c *http.Client, base, channel string) (string, error) {
	url := base + "/NEWESTa7." + channel
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	res, err := c.Do(req)
	if err != nil {
		return "", fmt.Errorf("cannot resolve channel %q: %w", channel, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("cannot resolve channel %q: GET %s: %s", channel, url, res.Status)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 4096))
	if err != nil {
		return "", fmt.Errorf("cannot resolve channel %q: %w", channel, err)
	}
	f := strings.Fields(string(body))
	if len(f) == 0 || !ValidVersion(f[0]) {
		if len(body) > 200 {
			body = body[:200]
		}
		// %q keeps it on one line, so in CI it cannot act as a workflow command.
		return "", fmt.Errorf("unexpected answer for channel %q from %s: %q", channel, url, body)
	}
	return f[0], nil
}
