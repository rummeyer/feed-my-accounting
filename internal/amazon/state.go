package amazon

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// Whether Amazon will let the next run in, told without asking Amazon — a login only to look
// would count against the account. What can be known: what the last run met at the sign-in, kept
// beside the profile; and whether the profile still holds the login's cookie at all. The cookie's
// own expiry says nothing: Amazon sets it a year ahead on every visit, and whether it asks for a
// code again is decided on its side.

// stateFile is kept beside the configuration, next to the profile.
const stateFile = "feed-my-accounting-amazon-login.json"

// loginCookie is the cookie Amazon's login lives in: without it, the next run signs in anew.
const loginCookie = "at-acbde"

// LoginState is what the last run met at Amazon's sign-in.
type LoginState struct {
	Checked time.Time `json:"checked"`          // the last run's look
	OK      bool      `json:"ok"`               // it got in
	Asked   string    `json:"asked,omitempty"`  // what the sign-in asked: otp, captcha, refused, asks, no-password
	SignIn  time.Time `json:"signIn,omitempty"` // the last sign-in with password, not only the cookie
}

// noteLogin keeps what a run met; nothing without a profile kept.
func noteLogin(profile string, ok bool, asked string, signedIn bool) {
	if profile == "" {
		return
	}
	path := filepath.Join(filepath.Dir(profile), stateFile)
	st := readState(path)
	st.Checked, st.OK, st.Asked = time.Now(), ok, asked
	if signedIn {
		st.SignIn = st.Checked
	}
	data, _ := json.Marshal(st)
	tmp := path + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		os.Rename(tmp, path)
	}
}

func readState(path string) LoginState {
	var st LoginState
	if data, err := os.ReadFile(path); err == nil {
		json.Unmarshal(data, &st)
	}
	return st
}

// LoginStatus is what can be told of the next run's login, by the profile at profile: what the
// last run met, and Cookie — whether the profile holds the login's cookie. Read from Chrome's
// cookie store as it lies, by the cookie's name: no value read, no browser started.
func LoginStatus(profile string) (st LoginState, cookie bool) {
	if profile == "" {
		return st, false
	}
	st = readState(filepath.Join(filepath.Dir(profile), stateFile))
	data, err := os.ReadFile(filepath.Join(profile, "Default", "Cookies"))
	return st, err == nil && bytes.Contains(data, []byte(loginCookie))
}
