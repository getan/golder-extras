package tgcli

// Version is reported by --version and by MCP initialization.
//
// It is a var, not a const, on purpose: a release injects the real version with
// `-ldflags -X .../tgcli.Version=<tag>`, and the linker cannot rewrite a const.
// With a const, every release archive reported this build-time default instead
// of its tag — which is exactly what v0.1.0 did.
var Version = "0.1.0-dev"
