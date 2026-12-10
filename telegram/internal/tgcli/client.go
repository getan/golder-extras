package tgcli

import (
	"context"
	"fmt"
	"os"
	"runtime"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
)

// apiCredentials reads the Telegram application id/hash. They identify the
// client application, not the account; the session file is the account
// credential. They come from the environment so no secret is baked into the
// binary or accepted from a model.
func apiCredentials() (int, string, error) {
	raw, hash := os.Getenv("GOLDER_TELEGRAM_API_ID"), os.Getenv("GOLDER_TELEGRAM_API_HASH")
	if raw == "" || hash == "" {
		return 0, "", fmt.Errorf("set GOLDER_TELEGRAM_API_ID and GOLDER_TELEGRAM_API_HASH (register an application at my.telegram.org)")
	}
	id := 0
	for _, r := range raw {
		if r < '0' || r > '9' {
			return 0, "", fmt.Errorf("GOLDER_TELEGRAM_API_ID %q is not a number", raw)
		}
		id = id*10 + int(r-'0')
	}
	if id <= 0 {
		return 0, "", fmt.Errorf("GOLDER_TELEGRAM_API_ID must be positive")
	}
	return id, hash, nil
}

// ignoreUpdates keeps the client from printing update-handling errors; the
// daemon reads state on demand rather than subscribing to a live feed.
func ignoreUpdates(context.Context, tg.UpdatesClass) error { return nil }

func newClient(state State, appID int, appHash string, updates telegram.UpdateHandler) *telegram.Client {
	return telegram.NewClient(appID, appHash, telegram.Options{
		SessionStorage: &session.FileStorage{Path: state.Session},
		UpdateHandler:  updates,
		Device: telegram.DeviceConfig{
			DeviceModel:    "Golder",
			SystemVersion:  runtime.GOOS,
			AppVersion:     Version,
			SystemLangCode: "en",
			LangCode:       "en",
		},
	})
}
