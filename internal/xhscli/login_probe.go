package xhscli

import "encoding/json"

// LoggedInProbeJS reads Xiaohongshu's own reactive login flag. The site hands
// anonymous visitors a web_session cookie too, so cookie presence alone is not
// evidence of a signed-in account.
const LoggedInProbeJS = `(() => {
  try {
    const state = window.__INITIAL_STATE__;
    if (!state || !state.user) return null;
    let value = state.user.loggedIn;
    if (value && typeof value === 'object') {
      if ('_value' in value) value = value._value;
      else if ('value' in value) value = value.value;
    }
    return typeof value === 'boolean' ? value : null;
  } catch (_) {
    return null;
  }
})()`

// ParseLoggedInProbe decodes the result of LoggedInProbeJS. Anything other
// than an explicit true is treated as not logged in.
func ParseLoggedInProbe(raw json.RawMessage) bool {
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return false
	}
	logged, ok := value.(bool)
	return ok && logged
}
