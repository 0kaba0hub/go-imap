package imapserver_test

import (
	"bufio"
	"net"
	"strings"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
)

// metadataSession answers METADATA with nothing; only its CAPABILITY matters.
type metadataSession struct {
	*imapmemserver.UserSession
}

func (metadataSession) GetMetadata(string, []string, *imap.GetMetadataOptions) (*imap.GetMetadataData, error) {
	return &imap.GetMetadataData{}, nil
}

func (metadataSession) SetMetadata(string, map[string]*[]byte) error { return nil }

// metadataAvailableSession says whether METADATA is on for its client.
type metadataAvailableSession struct {
	metadataSession
	available bool
}

func (s metadataAvailableSession) MetadataAvailable() bool { return s.available }

// newSessionConn is newCompressConn with the session newSess makes.
func newSessionConn(t *testing.T, caps imap.CapSet, newSess func(*imapmemserver.UserSession) imapserver.Session) *compressConn {
	t.Helper()
	mem := imapmemserver.New()
	user := imapmemserver.NewUser("u", "p")
	user.Create("INBOX", nil)
	mem.AddUser(user)
	srv := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return newSess(imapmemserver.NewUserSession(user)), nil, nil
		},
		InsecureAuth: true,
		Caps:         caps,
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go srv.Serve(ln) //nolint:errcheck
	nc, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { nc.Close() })
	cc := &compressConn{t: t, nc: nc, rd: bufio.NewReader(nc)}
	cc.line() // greeting
	return cc
}

func TestMetadataListedOnlyWhenTheSessionHasIt(t *testing.T) {
	for _, tc := range []struct {
		name string
		sess func(*imapmemserver.UserSession) imapserver.Session
		want bool
	}{
		{"no availability method", func(u *imapmemserver.UserSession) imapserver.Session { return metadataSession{u} }, true},
		{"available", func(u *imapmemserver.UserSession) imapserver.Session {
			return metadataAvailableSession{metadataSession{u}, true}
		}, true},
		{"off for this client", func(u *imapmemserver.UserSession) imapserver.Session {
			return metadataAvailableSession{metadataSession{u}, false}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cc := newSessionConn(t, imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapMetadata: {}}, tc.sess)
			if caps := compressCapLine(cc); strings.Contains(caps, "METADATA") {
				t.Fatalf("listed before login: %q", caps)
			}
			cc.login()
			caps := compressCapLine(cc)
			if got := strings.Contains(caps, " METADATA"); got != tc.want {
				t.Fatalf("METADATA listed %v after login, want %v: %q", got, tc.want, caps)
			}
			// The commands reach the session whatever CAPABILITY said.
			cc.send("g GETMETADATA \"\" /private/comment\r\n")
			if l := cc.until("g "); !strings.HasPrefix(l, "g OK") {
				t.Fatalf("GETMETADATA: %q", l)
			}
		})
	}
}
