package imapserver_test

import (
	"bufio"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
)

// idleJoinSession is still in Idle for a while after stop closes, as a session
// that records the end of its IDLE is. Poll notes when it runs while Idle has
// not returned; last is a plain field both write, so the race detector sees
// the same overlap.
type idleJoinSession struct {
	*imapmemserver.UserSession
	idling  atomic.Bool
	overlap atomic.Int32
	polled  chan struct{}
	last    string
}

func (s *idleJoinSession) Idle(w *imapserver.UpdateWriter, stop <-chan struct{}) error {
	s.idling.Store(true)
	defer s.idling.Store(false)
	<-stop
	time.Sleep(50 * time.Millisecond)
	s.last = "Idle"
	return nil
}

func (s *idleJoinSession) Poll(w *imapserver.UpdateWriter, allowExpunge bool) error {
	if s.idling.Load() {
		s.overlap.Add(1)
	}
	s.last = "Poll"
	select {
	case s.polled <- struct{}{}:
	default:
	}
	return s.UserSession.Poll(w, allowExpunge)
}

// TestIdleEndsBeforeTheNextCommand: whatever ends an IDLE -- DONE, another
// line, or the client going away -- the server polls the session only after
// its Idle has returned.
func TestIdleEndsBeforeTheNextCommand(t *testing.T) {
	for _, end := range []string{"DONE", "line", "eof"} {
		t.Run(end, func(t *testing.T) {
			mem := imapmemserver.New()
			user := imapmemserver.NewUser("u", "p")
			user.Create("INBOX", nil)
			mem.AddUser(user)
			sess := &idleJoinSession{UserSession: imapmemserver.NewUserSession(user), polled: make(chan struct{}, 8)}
			srv := imapserver.New(&imapserver.Options{
				NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
					return sess, nil, nil
				},
				InsecureAuth: true,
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
			rd := bufio.NewReader(nc)
			until := func(prefix string) {
				t.Helper()
				for {
					nc.SetReadDeadline(time.Now().Add(5 * time.Second))
					l, err := rd.ReadString('\n')
					if err != nil {
						t.Fatalf("waiting for %q: %v", prefix, err)
					}
					if strings.HasPrefix(l, prefix) {
						return
					}
				}
			}
			send := func(s string) {
				t.Helper()
				if _, err := fmt.Fprint(nc, s); err != nil {
					t.Fatal(err)
				}
			}
			until("* OK")
			send("a LOGIN u p\r\n")
			until("a OK")
			send("b SELECT INBOX\r\n")
			until("b OK")
			for len(sess.polled) > 0 {
				<-sess.polled
			}
			send("c IDLE\r\n")
			until("+")
			switch end {
			case "DONE":
				send("DONE\r\n")
				until("c OK")
			case "line":
				send("NOT-DONE\r\n")
				until("c BAD")
				send("d NOOP\r\n")
				until("d OK")
			case "eof":
				nc.(*net.TCPConn).CloseWrite()
			}
			select {
			case <-sess.polled:
			case <-time.After(5 * time.Second):
				if end != "eof" {
					t.Fatal("the session was not polled after the IDLE")
				}
			}
			// Let an Idle still running finish before the counters are read.
			time.Sleep(100 * time.Millisecond)
			if n := sess.overlap.Load(); n != 0 {
				t.Errorf("Poll ran %d times while Idle had not returned", n)
			}
		})
	}
}
