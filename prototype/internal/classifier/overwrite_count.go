package classifier

import "regexp"

// MostOverwritesOfOneKind counts, for each reader that precapture.Backup uses
// to save a file before a line overwrites it, how many commands of that
// reader's shapes the line holds, and returns the largest count. The readers
// are: ContentMutationTargets (sed -i, awk -i inplace, truncate, tee without
// -a, which save one command's files between them), CpOverwriteTarget (a cp
// onto a file that is there) and RawWriteOverwriteTarget (dd or mkfs onto a
// regular file). Each saves the first command of its kind, so a line with two
// of one kind saves one file and leaves the other overwritten. The caller
// treats a count above one as a line whose copy is not complete and says that
// undo will not bring the files back (#589, the ask rule of #552, D34 "unknown
// asks"). Over-counting only adds a warning, so a segment is counted whether
// or not it sits inside a substitution; one overwrite of each kind is saved
// whole and is not counted against another kind.
func MostOverwritesOfOneKind(cmd, wd string) int {
	cmd = readRedirects(cmd).args
	inPlace := 0
	for _, seg := range sedSegment.FindAllString(cmd, -1) {
		if sedInPlaceFlag.MatchString(seg) {
			inPlace++
		}
	}
	for _, seg := range awkSegment.FindAllString(cmd, -1) {
		if awkInPlaceFlag.MatchString(seg) {
			inPlace++
		}
	}
	inPlace += len(truncateSegment.FindAllString(cmd, -1))
	for _, seg := range teeSegment.FindAllString(cmd, -1) {
		if hasUnsafeTee(seg) {
			inPlace++
		}
	}
	copies := 0
	for _, seg := range cpInvocation.FindAllString(cmd, -1) {
		if _, ok := overwritesExistingIn(seg, wd); ok {
			copies++
		}
	}
	// Each dd or mkfs segment is read on its own, as RawWriteOverwriteTarget
	// reads the first.
	raw := 0
	for _, re := range []*regexp.Regexp{ddSegment, mkfsSegment} {
		for _, seg := range re.FindAllString(cmd, -1) {
			if _, ok := RawWriteOverwriteTarget(seg, wd); ok {
				raw++
			}
		}
	}
	return max(inPlace, copies, raw)
}
