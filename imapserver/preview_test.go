package imapserver_test

import (
	"bufio"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
)

// previewSession records what FETCH asked for and answers PREVIEW with a
// fixed text, so the test sees both the parse and the wire.
type previewSession struct {
	imapserver.Session
	mu   sync.Mutex
	got  []imap.FetchOptions
	text *string
}

func (s *previewSession) Fetch(w *imapserver.FetchWriter, _ imap.NumSet, options *imap.FetchOptions) error {
	s.mu.Lock()
	s.got = append(s.got, *options)
	s.mu.Unlock()
	m := w.CreateMessage(1)
	if options.UID {
		m.WriteUID(1)
	}
	if options.Preview != nil {
		m.WritePreview(s.text)
	}
	return m.Close()
}

func previewServer(t *testing.T, text *string) (*previewSession, func(line string) []string) {
	t.Helper()
	sess, run, _, _ := previewConn(t, text)
	return sess, run
}

func previewConn(t *testing.T, text *string) (*previewSession, func(line string) []string, net.Conn, *bufio.Reader) {
	t.Helper()
	mem := imapmemserver.New()
	user := imapmemserver.NewUser("u", "p")
	user.Create("INBOX", nil)
	mem.AddUser(user)
	sess := &previewSession{text: text}
	srv := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			sess.Session = mem.NewSession()
			return sess, nil, nil
		},
		InsecureAuth: true,
		Caps:         imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapCondStore: {}, imap.CapPreview: {}},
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
	rd.ReadString('\n') //nolint:errcheck // greeting
	n := 0
	run := func(line string) []string {
		n++
		tag := fmt.Sprintf("t%d", n)
		fmt.Fprintf(nc, "%s %s\r\n", tag, line)
		var out []string
		for {
			l, err := rd.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, l)
			if strings.HasPrefix(l, tag+" ") {
				return out
			}
		}
	}
	run("LOGIN u p")
	run("SELECT INBOX")
	return sess, run, nc, rd
}

// PREVIEW is read with and without (LAZY), in a list and alone, and the
// RFC 7162 modifiers after a lone PREVIEW stay FETCH modifiers.
func TestPreviewIsParsed(t *testing.T) {
	for _, tc := range []struct {
		cmd          string
		lazy, uid    bool
		changedSince uint64
	}{
		{"FETCH 1 (PREVIEW)", false, false, 0},
		{"FETCH 1 (PREVIEW (LAZY))", true, false, 0},
		{"FETCH 1 (UID PREVIEW (lazy) FLAGS)", true, true, 0},
		{"FETCH 1 (PREVIEW (LAZY LAZY))", true, false, 0},
		{"FETCH 1 PREVIEW", false, false, 0},
		{"FETCH 1 PREVIEW (LAZY)", true, false, 0},
		{"FETCH 1 PREVIEW (CHANGEDSINCE 5)", false, false, 5},
		{"UID FETCH 1 (PREVIEW (LAZY))", true, true, 0},
	} {
		t.Run(tc.cmd, func(t *testing.T) {
			text := "hello"
			sess, run := previewServer(t, &text)
			out := run(tc.cmd)
			if last := out[len(out)-1]; !strings.Contains(last, " OK ") {
				t.Fatalf("not OK: %q", out)
			}
			if len(sess.got) != 1 || sess.got[0].Preview == nil {
				t.Fatalf("PREVIEW not asked for: %+v", sess.got)
			}
			o := sess.got[0]
			if o.Preview.Lazy != tc.lazy || o.UID != tc.uid || o.ChangedSince != tc.changedSince {
				t.Errorf("lazy=%v uid=%v changedsince=%d, want %v %v %d",
					o.Preview.Lazy, o.UID, o.ChangedSince, tc.lazy, tc.uid, tc.changedSince)
			}
			if !strings.Contains(strings.Join(out, ""), `PREVIEW "hello"`) {
				t.Errorf("response: %q", out)
			}
		})
	}
}

// A word other than LAZY in PREVIEW's list is a client error.
func TestAnUnknownPreviewModifierIsBad(t *testing.T) {
	sess, run := previewServer(t, nil)
	out := run("FETCH 1 (PREVIEW (FAST))")
	if last := out[len(out)-1]; !strings.Contains(last, " BAD ") {
		t.Fatalf("answered %q", out)
	}
	if len(sess.got) != 0 {
		t.Errorf("the session was called: %+v", sess.got)
	}
}

// NIL for a lazy miss, a quoted string for ASCII and a literal for UTF-8.
func TestPreviewIsWritten(t *testing.T) {
	utf := "Привіт, світ"
	ascii := `say "hi"`
	for _, tc := range []struct {
		name string
		text *string
		want string
	}{
		{"nil", nil, "PREVIEW NIL)"},
		{"ascii", &ascii, `PREVIEW "say \"hi\""`},
		{"utf-8", &utf, fmt.Sprintf("PREVIEW {%d}\r\n%s)", len(utf), utf)},
		{"empty", new(string), `PREVIEW "")`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, run := previewServer(t, tc.text)
			out := strings.Join(run("FETCH 1 (PREVIEW (LAZY))"), "")
			if !strings.Contains(out, tc.want) {
				t.Errorf("response %q does not hold %q", out, tc.want)
			}
		})
	}
}

// PREVIEW is offered after login when the server's caps carry it, and not
// otherwise.
func TestPreviewIsOfferedAfterLogin(t *testing.T) {
	_, run := previewServer(t, nil)
	if out := strings.Join(run("CAPABILITY"), ""); !strings.Contains(out, " PREVIEW") {
		t.Errorf("CAPABILITY %q does not offer PREVIEW", out)
	}
}

// The same commands written one byte at a time parse as they do written
// whole: the choice between PREVIEW's list and the FETCH modifiers rests on
// the bytes, not on how much of the line had arrived.
func TestPreviewParsesTheSameWhenTheLineArrivesInBytes(t *testing.T) {
	for _, tc := range []struct {
		cmd          string
		lazy         bool
		changedSince uint64
	}{
		{"FETCH 1 PREVIEW (LAZY)", true, 0},
		{"FETCH 1 PREVIEW (lazy)", true, 0},
		{"FETCH 1 PREVIEW (CHANGEDSINCE 5)", false, 5},
		{"FETCH 1 PREVIEW", false, 0},
		{"FETCH 1 (PREVIEW (LAZY) UID)", true, 0},
	} {
		t.Run(tc.cmd, func(t *testing.T) {
			text := "hello"
			sess, _, nc, rd := previewConn(t, &text)
			line := "b " + tc.cmd + "\r\n"
			for i := 0; i < len(line); i++ {
				if _, err := nc.Write([]byte{line[i]}); err != nil {
					t.Fatal(err)
				}
				time.Sleep(2 * time.Millisecond)
			}
			for {
				l, err := rd.ReadString('\n')
				if err != nil {
					t.Fatal(err)
				}
				if strings.HasPrefix(l, "b ") {
					if !strings.Contains(l, " OK ") {
						t.Fatalf("answered %q", l)
					}
					break
				}
			}
			if len(sess.got) != 1 || sess.got[0].Preview == nil {
				t.Fatalf("PREVIEW not asked for: %+v", sess.got)
			}
			if o := sess.got[0]; o.Preview.Lazy != tc.lazy || o.ChangedSince != tc.changedSince {
				t.Errorf("lazy=%v changedsince=%d, want %v %d", o.Preview.Lazy, o.ChangedSince, tc.lazy, tc.changedSince)
			}
		})
	}
}
