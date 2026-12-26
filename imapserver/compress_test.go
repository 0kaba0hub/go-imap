package imapserver_test

import (
	"bufio"
	"errors"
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

// compressSession records the COMPRESS commands handed to it, as a proxy in
// front of the server would take them.
type compressSession struct {
	*imapmemserver.UserSession
	available bool
	fail      error

	mu    sync.Mutex
	calls []string
}

func (s *compressSession) CompressAvailable() bool { return s.available }

func (s *compressSession) Compress(tag, mechanism string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		err := s.fail
		s.fail = nil
		return err
	}
	s.calls = append(s.calls, tag+" "+mechanism)
	return nil
}

func (s *compressSession) seen() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.calls...)
}

type compressConn struct {
	t    *testing.T
	nc   net.Conn
	rd   *bufio.Reader
	sess *compressSession
	conn *imapserver.Conn

	mu   sync.Mutex
	tags []string
}

func newCompressConn(t *testing.T, available bool, caps imap.CapSet) *compressConn {
	t.Helper()
	mem := imapmemserver.New()
	user := imapmemserver.NewUser("u", "p")
	user.Create("INBOX", nil)
	mem.AddUser(user)
	cc := &compressConn{t: t}
	ready := make(chan struct{})
	srv := imapserver.New(&imapserver.Options{
		NewSession: func(c *imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			cc.sess = &compressSession{UserSession: imapmemserver.NewUserSession(user), available: available}
			cc.conn = c
			c.OnTaggedResponse(func(tag string) {
				cc.mu.Lock()
				cc.tags = append(cc.tags, tag)
				cc.mu.Unlock()
			})
			close(ready)
			return cc.sess, nil, nil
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
	cc.nc = nc
	cc.rd = bufio.NewReader(nc)
	<-ready
	cc.line() // greeting
	return cc
}

func (cc *compressConn) send(s string) {
	cc.t.Helper()
	if _, err := fmt.Fprint(cc.nc, s); err != nil {
		cc.t.Fatal(err)
	}
}

func (cc *compressConn) line() string {
	cc.t.Helper()
	cc.nc.SetReadDeadline(time.Now().Add(5 * time.Second))
	l, err := cc.rd.ReadString('\n')
	if err != nil {
		cc.t.Fatalf("read: %v", err)
	}
	return strings.TrimRight(l, "\r\n")
}

// until reads lines up to the one starting with prefix and returns it.
func (cc *compressConn) until(prefix string) string {
	cc.t.Helper()
	for {
		if l := cc.line(); strings.HasPrefix(l, prefix) {
			return l
		}
	}
}

func (cc *compressConn) taggedCount() int {
	cc.mu.Lock()
	defer cc.mu.Unlock()
	return len(cc.tags)
}

func (cc *compressConn) taggedTags() []string {
	cc.mu.Lock()
	defer cc.mu.Unlock()
	return append([]string(nil), cc.tags...)
}

func (cc *compressConn) login() {
	cc.t.Helper()
	cc.send("a LOGIN u p\r\n")
	if l := cc.until("a "); !strings.HasPrefix(l, "a OK") {
		cc.t.Fatalf("login: %q", l)
	}
}

// compressed sends COMPRESS and waits until the session has it, as a client
// waits for the proxy's OK before it sends anything more.
func (cc *compressConn) compressed(tag string, n int) {
	cc.t.Helper()
	cc.send(tag + " COMPRESS DEFLATE\r\n")
	deadline := time.Now().Add(5 * time.Second)
	for len(cc.sess.seen()) < n {
		if time.Now().After(deadline) {
			cc.t.Fatalf("COMPRESS %s never reached the session", tag)
		}
		time.Sleep(time.Millisecond)
	}
}

var compressCaps = imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapCompressDeflate: {}}

func compressCapLine(cc *compressConn) string {
	cc.send("c CAPABILITY\r\n")
	caps := cc.until("* CAPABILITY")
	cc.until("c ")
	return caps
}

func TestCompressOfferedOnlyAfterLoginWhenAvailable(t *testing.T) {
	cc := newCompressConn(t, true, compressCaps)
	if caps := compressCapLine(cc); strings.Contains(caps, "COMPRESS=DEFLATE") {
		t.Fatalf("offered before login: %q", caps)
	}
	cc.login()
	if caps := compressCapLine(cc); !strings.Contains(caps, "COMPRESS=DEFLATE") {
		t.Fatalf("not offered after login: %q", caps)
	}

	off := newCompressConn(t, false, compressCaps)
	off.login()
	if caps := compressCapLine(off); strings.Contains(caps, "COMPRESS=DEFLATE") {
		t.Fatalf("offered on a connection that cannot be compressed: %q", caps)
	}
	off.send("z COMPRESS DEFLATE\r\n")
	if l := off.until("z "); !strings.HasPrefix(l, "z BAD") {
		t.Fatalf("COMPRESS on a connection that cannot be compressed: %q", l)
	}
	if got := off.sess.seen(); len(got) != 0 {
		t.Fatalf("handed to the session: %v", got)
	}

	nocap := newCompressConn(t, true, imap.CapSet{imap.CapIMAP4rev1: {}})
	nocap.login()
	if caps := compressCapLine(nocap); strings.Contains(caps, "COMPRESS=DEFLATE") {
		t.Fatalf("offered without the server capability: %q", caps)
	}
}

// The server hands COMPRESS to the session and writes no tagged response of
// its own. It keeps no state of its own about compression: a second COMPRESS
// reaches the session too, which alone knows whether it compresses.
func TestCompressHandedToTheSession(t *testing.T) {
	cc := newCompressConn(t, true, compressCaps)
	cc.login()
	cc.compressed("b", 1)
	// The next line the client reads answers the next command: nothing was
	// written for b.
	cc.send("c NOOP\r\n")
	if l := cc.line(); !strings.HasPrefix(l, "c OK") {
		t.Fatalf("after COMPRESS: %q", l)
	}
	cc.compressed("d", 2)
	cc.send("e NOOP\r\n")
	if l := cc.line(); !strings.HasPrefix(l, "e OK") {
		t.Fatalf("after the second COMPRESS: %q", l)
	}
	if got := cc.sess.seen(); len(got) != 2 || got[0] != "b DEFLATE" || got[1] != "d DEFLATE" {
		t.Fatalf("session saw %v", got)
	}
}

func TestCompressMechanismIsCaseInsensitive(t *testing.T) {
	cc := newCompressConn(t, true, compressCaps)
	cc.login()
	cc.send("b compress deflate\r\n")
	deadline := time.Now().Add(5 * time.Second)
	for len(cc.sess.seen()) < 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	cc.send("c NOOP\r\n")
	if l := cc.until("c "); !strings.HasPrefix(l, "c OK") {
		t.Fatalf("after COMPRESS: %q", l)
	}
	if got := cc.sess.seen(); len(got) != 1 || got[0] != "b DEFLATE" {
		t.Fatalf("session saw %v", got)
	}
}

func TestCompressRefusals(t *testing.T) {
	cc := newCompressConn(t, true, compressCaps)

	cc.send("a COMPRESS DEFLATE\r\n")
	if l := cc.until("a "); !strings.HasPrefix(l, "a BAD") && !strings.HasPrefix(l, "a NO") {
		t.Fatalf("COMPRESS before login: %q", l)
	}
	cc.send("l LOGIN u p\r\n")
	if l := cc.until("l "); !strings.HasPrefix(l, "l OK") {
		t.Fatalf("login: %q", l)
	}

	cc.send("b COMPRESS ZSTD\r\n")
	if l := cc.until("b "); l != "b NO Unsupported compression mechanism" {
		t.Fatalf("other mechanism: %q", l)
	}
	cc.send("c COMPRESS\r\n")
	if l := cc.until("c "); !strings.HasPrefix(l, "c BAD") {
		t.Fatalf("no mechanism: %q", l)
	}
	cc.send("d COMPRESS DEFLATE extra\r\n")
	if l := cc.until("d "); !strings.HasPrefix(l, "d BAD") {
		t.Fatalf("an argument too many: %q", l)
	}
	// The client must wait for the OK before it sends more.
	cc.send("e COMPRESS DEFLATE\r\nf NOOP\r\n")
	if l := cc.until("e "); l != "e BAD Client did not wait for COMPRESS reply before sending more data" {
		t.Fatalf("data behind COMPRESS: %q", l)
	}
	if l := cc.until("f "); !strings.HasPrefix(l, "f OK") {
		t.Fatalf("the command behind a refused COMPRESS: %q", l)
	}
	if got := cc.sess.seen(); len(got) != 0 {
		t.Fatalf("a refused COMPRESS reached the session: %v", got)
	}
}

// A session that cannot start compression answers through the server, and the
// client may try again.
func TestCompressSessionError(t *testing.T) {
	cc := newCompressConn(t, true, compressCaps)
	cc.login()
	cc.sess.fail = &imap.Error{Type: imap.StatusResponseTypeNo, Code: "LIMIT", Text: "Too many compressed sessions"}
	cc.send("b COMPRESS DEFLATE\r\n")
	if l := cc.until("b "); l != "b NO [LIMIT] Too many compressed sessions" {
		t.Fatalf("refused by the session: %q", l)
	}
	cc.sess.fail = errors.New("side channel closed")
	cc.send("c COMPRESS DEFLATE\r\n")
	if l := cc.until("c "); !strings.HasPrefix(l, "c NO [SERVERBUG]") {
		t.Fatalf("failed in the session: %q", l)
	}
	cc.compressed("d", 1)
	cc.send("e NOOP\r\n")
	if l := cc.until("e "); !strings.HasPrefix(l, "e OK") {
		t.Fatalf("after COMPRESS: %q", l)
	}
	if got := cc.sess.seen(); len(got) != 1 || got[0] != "d DEFLATE" {
		t.Fatalf("session saw %v", got)
	}
}

// The hook runs once for every tagged response, whichever function wrote it,
// never for untagged ones or a COMPRESS handed to the session. Each family of
// commands that writes its own tagged line is here.
func TestOnTaggedResponseRunsForEveryTaggedResponse(t *testing.T) {
	cc := newCompressConn(t, true, imap.CapSet{
		imap.CapIMAP4rev1: {}, imap.CapCompressDeflate: {}, imap.CapMove: {}, imap.CapID: {}, imap.CapUIDPlus: {},
	})
	if n := cc.taggedCount(); n != 0 {
		t.Fatalf("the greeting counted as tagged: %d", n)
	}
	want := 0
	step := func(tag, cmd, status string) {
		t.Helper()
		cc.send(cmd)
		if l := cc.until(tag + " "); !strings.HasPrefix(l, tag+" "+status) {
			t.Fatalf("%q answered %q, want %s", strings.TrimSpace(cmd), l, status)
		}
		want++
		waitTagged(t, cc, want)
	}
	step("i", "i ID (\"name\" \"test\")\r\n", "OK")                       // ID: its own tagged OK
	step("a", "a AUTHENTICATE PLAIN AHUAcA==\r\n", "OK [CAPABILITY")      // AUTHENTICATE: CAPABILITY OK
	step("s", "s SELECT INBOX\r\n", "OK")                                 // SELECT: its own tagged OK
	step("p", "p APPEND INBOX {11+}\r\nhello world\r\n", "OK [APPENDUID") // APPEND
	step("o", "o CREATE Other\r\n", "OK")                                 // the common path
	step("c", "c COPY 1 Other\r\n", "OK [COPYUID")                        // COPY: COPYUID OK
	step("m", "m UID MOVE 1 Other\r\n", "OK")                             // MOVE: untagged EXPUNGE, then OK
	step("n", "n SELECT Missing\r\n", "NO")                               // a NO
	step("b", "b FOO\r\n", "BAD")                                         // a BAD
	step("z", "z COMPRESS ZSTD\r\n", "NO")                                // a COMPRESS refused by the server
	// A COMPRESS handed to the session writes no tagged response.
	cc.compressed("e", 1)
	step("f", "f NOOP\r\n", "OK")
	// Each run carries its own response's tag, in order; the handed-over
	// COMPRESS has none.
	if got, want := strings.Join(cc.taggedTags(), " "), "i a s p o c m n b z f"; got != want {
		t.Fatalf("tags %q, want %q", got, want)
	}
}

func waitTagged(t *testing.T, cc *compressConn, want int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if n := cc.taggedCount(); n == want {
			return
		} else if n > want {
			t.Fatalf("tagged responses %d, want %d", n, want)
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("tagged responses %d, want %d", cc.taggedCount(), want)
}
