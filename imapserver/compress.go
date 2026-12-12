package imapserver

import (
	"strings"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/internal/imapwire"
)

// handleCompress checks a COMPRESS command (RFC 4978) and hands it to the
// session, which starts compression and answers the tag itself. Only DEFLATE
// is taken: other mechanisms cost far more memory to decompress. Whether
// compression is already on is known only where it runs, so a second COMPRESS
// is handed over too and refused there with NO [COMPRESSIONACTIVE].
func (c *Conn) handleCompress(tag string, dec *imapwire.Decoder) error {
	var mechanism string
	if !dec.ExpectSP() || !dec.ExpectAtom(&mechanism) || !dec.ExpectCRLF() {
		return dec.Err()
	}
	if err := c.checkState(imap.ConnStateAuthenticated); err != nil {
		return err
	}

	if !strings.EqualFold(mechanism, "DEFLATE") {
		return &imap.Error{
			Type: imap.StatusResponseTypeNo,
			Text: "Unsupported compression mechanism",
		}
	}
	// The client must wait for the tagged OK before it compresses
	// (RFC 4978 §3); bytes already behind the command were sent too early.
	if c.br.Buffered() > 0 {
		return &imap.Error{
			Type: imap.StatusResponseTypeBad,
			Text: "Client did not wait for COMPRESS reply before sending more data",
		}
	}

	return c.session.(SessionCompress).Compress(tag, "DEFLATE")
}
