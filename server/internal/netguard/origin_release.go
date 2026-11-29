//go:build !e2e

package netguard

// e2eLoopbackOrigin is false in every release build: a link to this machine never reaches a customer.
const e2eLoopbackOrigin = false
