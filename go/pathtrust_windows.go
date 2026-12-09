package main

// trustedPathTarget follows no links on Windows: a normal user can make a
// junction, so a recorded entry matches only by its cleaned text.
func trustedPathTarget(string) (string, bool) { return "", false }
