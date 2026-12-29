package mpegts

import (
	"bytes"
	"encoding/binary"
)

// g711Info starts the registration_descriptor that gives the sample rate of a
// PCMA or PCMU stream. The rate follows as a big endian uint32. No standard
// defines it: a sender and go2rtc use it for a rate other than 8000.
var g711Info = []byte{
	0x05,               // descriptor_tag
	0x08,               // descriptor_length
	'G', '7', '1', '1', // format_identifier
}

// g711ClockRate returns the sample rate from the ES info of the PMT, 8000
// without the descriptor.
func g711ClockRate(info []byte) uint32 {
	if rate, ok := bytes.CutPrefix(info, g711Info); ok && len(rate) >= 4 {
		if rate := binary.BigEndian.Uint32(rate); rate >= 8000 && rate <= 48000 {
			return rate
		}
	}
	return 8000
}
