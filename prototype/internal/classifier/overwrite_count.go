package classifier

import "regexp"

// OverwritingCommands counts the commands of a line that overwrite a file in
// place by a shape ContentMutationTargets, CpOverwriteTarget or
// RawWriteOverwriteTarget reads: sed -i, awk -i inplace, truncate, tee without
// -a, a cp onto a file that is there, and dd or mkfs onto a regular file.
// Those readers take the first command of their shape, so a line with two of
// them saves one file and leaves the other overwritten. The caller treats a
// count above one as a line whose copy is not complete, and says that undo
// will not bring the files back (#589, the ask rule of #552, D34 "unknown
// asks"). Over-counting only adds a warning; under-counting leaves a file
// lost without one, so a segment is counted when its text has the shape,
// whether or not it sits inside a substitution.
func OverwritingCommands(cmd, wd string) int {
	cmd = readRedirects(cmd).args
	n := 0
	for _, seg := range sedSegment.FindAllString(cmd, -1) {
		if sedInPlaceFlag.MatchString(seg) {
			n++
		}
	}
	for _, seg := range awkSegment.FindAllString(cmd, -1) {
		if awkInPlaceFlag.MatchString(seg) {
			n++
		}
	}
	n += len(truncateSegment.FindAllString(cmd, -1))
	for _, seg := range teeSegment.FindAllString(cmd, -1) {
		if hasUnsafeTee(seg) {
			n++
		}
	}
	for _, seg := range cpInvocation.FindAllString(cmd, -1) {
		if _, ok := overwritesExistingIn(seg, wd); ok {
			n++
		}
	}
	// Each dd or mkfs segment is read on its own, as RawWriteOverwriteTarget
	// reads the first.
	for _, re := range []*regexp.Regexp{ddSegment, mkfsSegment} {
		for _, seg := range re.FindAllString(cmd, -1) {
			if _, ok := RawWriteOverwriteTarget(seg, wd); ok {
				n++
			}
		}
	}
	return n
}
