// Package api wraps the NetEase Cloud Music endpoints this program needs.
//
// The upstream library (go-musicfox/netease-music) returns (code, rawJSON) for
// every call and does its own signing, so this package's job is three things
// only: parse the fields a player actually uses, keep the cookie jar that makes
// a login persist, and turn a non-200 into an error with the server's message.
package api
