package bapi

import "net/http"

// SetTransportForTest swaps the HTTP transport; tests use it to observe the
// exact request the client would send. It is not used by production code and
// exists so a failing live call can be reproduced without the network.
func (c *Client) SetTransportForTest(rt http.RoundTripper) { c.http.Transport = rt }
