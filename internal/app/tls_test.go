package app

import (
	"bytes"
	"crypto/tls"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A certificate of your own is read again after its files change, so renewing
// it needs no restart, and a file that is broken does not take the good one
// away.
func TestCertificateFilesAreReadAgain(t *testing.T) {
	dir := t.TempDir()
	cert, key := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	at := time.Now().Add(-time.Hour)
	write := func(file string, data []byte) {
		t.Helper()
		at = at.Add(time.Minute) // a file system may keep only whole seconds
		if err := os.WriteFile(file, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(file, at, at); err != nil {
			t.Fatal(err)
		}
	}
	refused := func(certFile, keyFile, want string) {
		t.Helper()
		if _, err := newCertReloader(certFile, keyFile); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %q", err, want)
		}
	}
	refused(cert, "", "tls needs both cert_file and key_file")
	refused(cert, key, "tls certificate: ")
	first, second := madeCert(t), madeCert(t) // each has the key and the certificate
	write(cert, first)
	refused(cert, key, "tls key: ")
	write(key, second)
	refused(cert, key, "tls: ") // the key of another certificate
	write(key, first)

	r, err := newCertReloader(cert, key)
	if err != nil {
		t.Fatal(err)
	}
	served := func() []byte {
		t.Helper()
		c, err := r.config().GetCertificate(&tls.ClientHelloInfo{})
		if err != nil {
			t.Fatal(err)
		}
		return c.Certificate[0]
	}
	old := served()
	write(cert, second)
	write(key, second)
	if !bytes.Equal(served(), old) {
		t.Error("the files are looked at again within the same minute")
	}
	r.checked = time.Time{} // a minute later
	renewed := served()
	if bytes.Equal(renewed, old) {
		t.Error("the renewed certificate is not served")
	}
	write(cert, []byte("half a file"))
	r.checked = time.Time{}
	if !bytes.Equal(served(), renewed) {
		t.Error("a broken file took the good certificate away")
	}
}
