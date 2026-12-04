package main

// fileErr is fileChange's error for an agent's commit: made in the store folder, or,
// with arriving, looked at as an object, where a repair passes on its
// measurable conditions.
func (ch *change) fileErr(e nameStatus, all []nameStatus, arriving bool) error {
	f := ch.fileChange(e, all, hold{objects: arriving, onBranch: arriving})
	if f == nil {
		return nil
	}
	return f.err
}
