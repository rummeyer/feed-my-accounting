package amazon

import (
	"os"
	"path/filepath"
	"testing"
)

// What the last run met, and the login's cookie in the profile: told without asking Amazon.
func TestLoginStatus(t *testing.T) {
	profile := filepath.Join(t.TempDir(), "feed-my-accounting-amazon-browser")
	if st, cookie := LoginStatus(profile); cookie || !st.Checked.IsZero() {
		t.Fatalf("no profile: %+v %v", st, cookie)
	}
	os.MkdirAll(filepath.Join(profile, "Default"), 0o700)
	os.WriteFile(filepath.Join(profile, "Default", "Cookies"), []byte("SQLite format 3\x00 .amazon.de at-acbde ..."), 0o600)

	noteLogin(profile, false, "otp", false)
	st, cookie := LoginStatus(profile)
	if !cookie || st.OK || st.Asked != "otp" || st.Checked.IsZero() || !st.SignIn.IsZero() {
		t.Errorf("stopped at the code: %+v %v", st, cookie)
	}
	noteLogin(profile, true, "otp", true)
	if st, _ := LoginStatus(profile); !st.OK || st.SignIn.IsZero() {
		t.Errorf("in, with the code: %+v", st)
	}
	noteLogin(profile, true, "", false)
	if st2, _ := LoginStatus(profile); !st2.OK || st2.Asked != "" || st2.SignIn.IsZero() {
		t.Errorf("still logged in: the sign-in kept: %+v", st2)
	}
}

// The cookie store read again only once it changed: first without the cookie, then with it.
func TestHasCookieRereadsOnChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Cookies")
	os.WriteFile(path, []byte("no login here"), 0o600)
	if hasCookie(path) || hasCookie(path) {
		t.Fatal("a cookie without one")
	}
	os.WriteFile(path, []byte("the cookie at-acbde now"), 0o600)
	if !hasCookie(path) {
		t.Fatal("the cookie not seen after the store changed")
	}
	os.Remove(path)
	if hasCookie(path) {
		t.Fatal("a cookie without a store")
	}
}
