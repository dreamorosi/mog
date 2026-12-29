package graphapi

import "net/http"

const immutableIDPreference = `IdType="ImmutableId"`

// immutableIDHeader adds the immutable-ID preference to header when the
// client is configured for it. A nil header is allocated only when needed.
func (c *Client) immutableIDHeader(header http.Header) http.Header {
	if !c.immutableIDs {
		return header
	}
	if header == nil {
		header = http.Header{}
	}
	header.Add(preferHeader, immutableIDPreference)
	return header
}
