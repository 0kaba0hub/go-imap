package imapserver_test

import (
	"bufio"
	"fmt"
	"net"
	"strings"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
)

// A connection greeted with Resume starts in the selected state with the
// extensions enabled: a FETCH needs no SELECT. Without Resume the same
// FETCH is refused for the state.
func TestAResumedConnectionStartsSelected(t *testing.T) {
	for _, resume := range []bool{true, false} {
		user := imapmemserver.NewUser("u", "p")
		user.Create("INBOX", nil)
		if _, err := user.Append("INBOX", strings.NewReader("Subject: a\r\n\r\nb\r\n"), &imap.AppendOptions{}); err != nil {
			t.Fatal(err)
		}
		var conn *imapserver.Conn
		srv := imapserver.New(&imapserver.Options{
			NewSession: func(c *imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
				conn = c
				sess := imapmemserver.NewUserSession(user)
				gd := &imapserver.GreetingData{PreAuth: true}
				if resume {
					if _, err := sess.Select("INBOX", &imap.SelectOptions{}); err != nil {
						return nil, nil, err
					}
					gd.Resume = &imapserver.ResumeState{Enabled: imap.CapSet{imap.CapCondStore: {}}, Selected: true}
				}
				return sess, gd, nil
			},
			InsecureAuth: true,
			Caps:         imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapCondStore: {}},
		})
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		go srv.Serve(ln) //nolint:errcheck
		nc, err := net.Dial("tcp", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		rd := bufio.NewReader(nc)
		if l, _ := rd.ReadString('\n'); !strings.HasPrefix(l, "* PREAUTH") {
			t.Fatalf("greeting %q", l)
		}
		fmt.Fprint(nc, "a FETCH 1 (UID)\r\n")
		var last string
		for {
			l, err := rd.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			if strings.HasPrefix(l, "a ") {
				last = l
				break
			}
		}
		want := "a OK"
		if !resume {
			want = "a BAD"
		}
		if !strings.HasPrefix(last, want) {
			t.Errorf("resume %v: FETCH answered %q, want %s", resume, last, want)
		}
		if got := conn.EnabledCaps().Has(imap.CapCondStore); got != resume {
			t.Errorf("resume %v: CONDSTORE enabled %v", resume, got)
		}
		nc.Close()
		ln.Close()
	}
}
