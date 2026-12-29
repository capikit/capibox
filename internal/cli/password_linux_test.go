package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/capikit/capibox/internal/auth"
	"github.com/capikit/capibox/internal/store"
)

// typed puts a terminal in the place of the standard input, with this written
// on it as if by a person. What it returns is all that the terminal showed.
func typed(t *testing.T, text string) (shown func() string) {
	t.Helper()
	person, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK, 0)
	if err != nil {
		t.Skip("no terminals here: ", err)
	}
	t.Cleanup(func() { person.Close() })
	n, err := unix.IoctlGetInt(int(person.Fd()), unix.TIOCGPTN)
	if err == nil {
		err = unix.IoctlSetPointerInt(int(person.Fd()), unix.TIOCSPTLCK, 0)
	}
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Typed once the question was asked: what comes sooner is shown, as in
	// any terminal.
	ready := make(chan struct{})
	go func() {
		defer close(ready)
		for range 200 {
			if m, err := unix.IoctlGetTermios(int(program.Fd()), unix.TCGETS); err != nil || m.Lflag&unix.ECHO == 0 {
				break
			}
			unix.Nanosleep(&unix.Timespec{Nsec: 10e6}, nil)
		}
		_, _ = io.WriteString(person, text)
	}()
	stdin := os.Stdin
	os.Stdin = program
	return func() string {
		<-ready
		os.Stdin = stdin
		program.Close()
		b, _ := io.ReadAll(person) // ends with an error, as nobody is on the other side
		return string(b)
	}
}

// The password of a new account is asked twice, and never shown.
func TestCreateAsksThePasswordTwice(t *testing.T) {
	dsn := "file:" + filepath.Join(t.TempDir(), "shop.db")
	t.Setenv("CAPIBOX_DATA_DIR", t.TempDir())
	t.Setenv("CAPIBOX_DB_DSN", dsn)
	t.Setenv("CAPIBOX_NEW_PASSWORD", "")
	create := []string{"local", "user", "create", "--email", "ana@example.com", "--name", "Ana"}
	const password = "a long enough password"

	for _, c := range []struct{ typed, want string }{
		{password + "\nanother long password\n", "the two passwords differ"},
		{"short\nshort\n", "8 characters"},
	} {
		shown := typed(t, c.typed)
		err := capibox(context.Background(), create...)
		if s := shown(); err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(s, "password") || strings.Contains(s, "short") {
			t.Errorf("typed %q: %v, want %q; the terminal showed %q", c.typed, err, c.want, s)
		}
	}
	shown := typed(t, password+"\n"+password+"\n")
	out := runCLI(t, create...)
	if s := shown(); !strings.Contains(out, "ana@example.com created (admin: true)") || strings.Contains(out+s, password) {
		t.Fatalf("it says %q, and the terminal showed %q", out, s)
	}
	st, err := store.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if u, err := st.UserByEmail(context.Background(), "ana@example.com"); err != nil || !auth.CheckPassword(u.PasswordHash, password) {
		t.Errorf("the password that was typed does not work: %v", err)
	}
}

// With no terminal to ask on, it says how to give the password.
func TestCreateWithoutATerminal(t *testing.T) {
	t.Setenv("CAPIBOX_DATA_DIR", t.TempDir())
	t.Setenv("CAPIBOX_NEW_PASSWORD", "")
	err := capibox(context.Background(), "local", "user", "create", "--email", "ana@example.com", "--name", "Ana")
	if err == nil || !strings.Contains(err.Error(), "no terminal to ask the password on; set CAPIBOX_NEW_PASSWORD") {
		t.Errorf("%v", err)
	}
}
