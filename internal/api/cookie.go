package api

import (
	"fmt"
	"net/http/cookiejar"
	"strings"

	"github.com/go-musicfox/netease-music/util"
)

// seedCookie writes name=value pairs into the global jar. It reuses the
// library AddCookiesToJar so the jar this program saves has the shape the
// library itself reads back.
func (c *Client) seedCookie(raw string) error {
	pairs := map[string]string{}
	for _, part := range strings.Split(raw, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		name, value, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		if name == "" {
			continue
		}
		pairs[name] = value
	}
	if len(pairs) == 0 {
		return fmt.Errorf("cookie has no name=value pairs")
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return err
	}
	util.AddCookiesToJar(jar, pairs, "https://music.163.com")
	util.SetGlobalCookieJar(jar)
	return nil
}
