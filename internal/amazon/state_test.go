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
