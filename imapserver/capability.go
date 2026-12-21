package imapserver

import (
	"fmt"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/internal/imapwire"
)

func (c *Conn) handleCapability(dec *imapwire.Decoder) error {
	if !dec.ExpectCRLF() {
		return dec.Err()
	}

	enc := newResponseEncoder(c)
	defer enc.end()
	enc.Atom("*").SP().Atom("CAPABILITY")
	for _, c := range c.availableCaps() {
		enc.SP().Atom(string(c))
	}
	return enc.CRLF()
}

// availableCaps returns the capabilities supported by the server.
//
// They depend on the connection state.
//
// Some extensions (e.g. SASL-IR, ENABLE) don't require backend support and
// thus are always enabled.
func (c *Conn) availableCaps() []imap.Cap {
	available := c.server.options.caps()

	var caps []imap.Cap
	addAvailableCaps(&caps, available, []imap.Cap{
		imap.CapIMAP4rev2,
		imap.CapIMAP4rev1,
	})
	if len(caps) == 0 {
		panic("imapserver: must support at least IMAP4rev1 or IMAP4rev2")
	}

	if available.Has(imap.CapIMAP4rev1) {
		caps = append(caps, imap.CapSASLIR)
		if !available.Has(imap.CapLiteralPlus) {
			caps = append(caps, imap.CapLiteralMinus)
		}
	}
	if c.canStartTLS() {
		caps = append(caps, imap.CapStartTLS)
	}
	// ID is valid in any state (RFC 2971 §3.1) and clients send it before
	// authenticating, to name themselves in the server's logs -- so it is
	// advertised here rather than in the authenticated-only block below.
	if _, ok := c.session.(SessionID); ok && available.Has(imap.CapID) {
		caps = append(caps, imap.CapID)
	}
	if c.canAuth() {
		mechs := []string{"PLAIN"}
		if authSess, ok := c.session.(SessionSASL); ok {
			mechs = authSess.AuthenticateMechanisms()
		}
		for _, mech := range mechs {
			caps = append(caps, imap.Cap("AUTH="+mech))
		}
	} else if c.state == imap.ConnStateNotAuthenticated {
		caps = append(caps, imap.CapLoginDisabled)
	}
	if c.state == imap.ConnStateAuthenticated || c.state == imap.ConnStateSelected {
		if available.Has(imap.CapIMAP4rev1) {
			// IMAP4rev1-specific capabilities that don't require backend
			// support and are not applicable to IMAP4rev2
			caps = append(caps, []imap.Cap{
				imap.CapUnselect,
				imap.CapEnable,
				imap.CapIdle,
				imap.CapUTF8Accept,
			}...)

			// IMAP4rev1-specific capabilities which require backend support
			// and are not applicable to IMAP4rev2
			addAvailableCaps(&caps, available, []imap.Cap{
				imap.CapNamespace,
				imap.CapUIDPlus,
				imap.CapESearch,
				imap.CapSearchRes,
				imap.CapListExtended,
				imap.CapListStatus,
				imap.CapMove,
				imap.CapStatusSize,
				imap.CapBinary,
				imap.CapChildren,
			})
		}

		// Capabilities which require backend support and apply to both
		// IMAP4rev1 and IMAP4rev2
		addAvailableCaps(&caps, available, []imap.Cap{
			imap.CapSpecialUse,
			imap.CapCreateSpecialUse,
			imap.CapLiteralPlus,
			imap.CapUnauthenticate,
			imap.CapCondStore, // RFC 7162 §3 — see fetch/store/search/select/status.go
			imap.CapQResync,   // RFC 7162 §4 — see enable.go, expunge.go, select.go
			imap.CapObjectID,  // RFC 8474 — see select.go, status.go, fetch.go
			imap.CapNotify,    // RFC 5465 — see notify.go
			imap.CapPreview,   // RFC 8970 — see fetch.go
		})

		// COMPRESS=DEFLATE — RFC 4978, for a session whose connection can
		// be compressed
		if sess, ok := c.session.(SessionCompress); ok && available.Has(imap.CapCompressDeflate) && sess.CompressAvailable() {
			caps = append(caps, imap.CapCompressDeflate)
		}

		// METADATA capability
		if _, ok := c.session.(SessionMetadata); ok && available.Has(imap.CapMetadata) && metadataAvailable(c.session) {
			caps = append(caps, imap.CapMetadata)
		}

		// ACL capability — RFC 4314
		if _, ok := c.session.(SessionACL); ok && available.Has(imap.CapACL) {
			caps = append(caps, imap.CapACL)
		}

		// QUOTA capability — RFC 9208
		if _, ok := c.session.(SessionQuota); ok && available.Has(imap.CapQuota) {
			caps = append(caps, imap.CapQuota)
		}
		// SORT and THREAD — RFC 5256
		if _, ok := c.session.(SessionSort); ok && available.Has(imap.CapSort) {
			caps = append(caps, imap.CapSort)
		}
		if _, ok := c.session.(SessionThread); ok {
			for _, alg := range available.ThreadAlgorithms() {
				caps = append(caps, imap.ThreadCap(alg))
			}
		}

		if appendLimitSession, ok := c.session.(SessionAppendLimit); ok {
			limit := appendLimitSession.AppendLimit()
			caps = append(caps, imap.Cap(fmt.Sprintf("APPENDLIMIT=%d", limit)))
		} else {
			addAvailableCaps(&caps, available, []imap.Cap{imap.CapAppendLimit})
		}
	}
	return caps
}

func addAvailableCaps(caps *[]imap.Cap, available imap.CapSet, l []imap.Cap) {
	for _, c := range l {
		if available.Has(c) {
			*caps = append(*caps, c)
		}
	}
}

// metadataAvailable is false only for a session that says METADATA is off for
// its client.
func metadataAvailable(sess Session) bool {
	if m, ok := sess.(SessionMetadataAvailable); ok {
		return m.MetadataAvailable()
	}
	return true
}
