//go:build e2e

package netguard

// e2eLoopbackOrigin lets an end-to-end build, whose servers listen on 127.0.0.1, send the feedback links
// of a reply AI sent to that address, so the journeys can open them. Only binaries built with -tags e2e
// contain it; release builds never link to this machine.
const e2eLoopbackOrigin = true
