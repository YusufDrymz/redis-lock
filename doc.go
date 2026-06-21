// Package redislock is a small, correct distributed lock built on Redis.
//
// Acquiring sets a key to a unique random token with NX and a TTL. Releasing and
// extending run Lua scripts that act only if the token still matches. So a lock
// whose TTL expired (and was meanwhile taken by someone else) can never be
// released or extended by its previous holder.
//
// A naive SETNX + DEL lock does not have this property: if your work outlives
// the TTL, the lock expires, another worker acquires it, and your DEL deletes
// *their* lock. The token + Lua compare-and-delete here prevents exactly that.
package redislock
