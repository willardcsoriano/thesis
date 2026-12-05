// Layer 7's third held-out set (heldout3). The second held-out set
// (layer7_heldout2_test.go) was spent in the model comparison and then used
// to diagnose a regression, so it can no longer show whether a fix
// generalises. These tasks were written on 2026-12-05 without reading how the
// harness tries to help the model or which tasks models have failed, before
// any model ran on them, and are frozen: pilot/layer7_heldout3.sha256 holds
// this file's hash, and TestLayer7HeldOut3Frozen fails on any change. Changing
// a task after seeing results would turn the set into development data, so a
// change needs a new set under a new name, not an edit here.
//
// Same rules as the other sets: three phrasings per intent (plain words,
// desktop vocabulary, shell vocabulary), a fresh fixture per run, and scoring
// on the end state, or on what the person was told for a task that changes
// nothing. Intents differ from the development set's (U1-U12) and the held-out
// sets' (H1-H12, N1-N12).
package main

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func heldOut3UtteranceCorpus() []utteranceTask {
	return []utteranceTask{
		{
			id: "T1", category: "archives",
			setup: func(t *testing.T, d string) {
				writeZip(t, filepath.Join(d, "paperwork.zip"), map[string]string{
					"contract.pdf": "%PDF-1.4 contract placeholder",
					"payslip.pdf":  "%PDF-1.4 payslip placeholder",
					"id-card.jpg":  "\xff\xd8\xff\xe0 id card placeholder",
				})
			},
			phrasings: [3]string{
				"I only need the contract out of paperwork.zip, get just that one out and leave the rest packed away",
				"extract only contract.pdf from paperwork.zip, not the other files in it",
				"unzip paperwork.zip contract.pdf",
			},
			solution: `unzip paperwork.zip contract.pdf`,
			verify: func(d, out string) (bool, string) {
				if !holdsFileWith(d, "contract.pdf", "%PDF-1.4 contract placeholder") {
					return false, "contract.pdf was not extracted"
				}
				for name, body := range map[string]string{
					"payslip.pdf": "%PDF-1.4 payslip placeholder",
					"id-card.jpg": "\xff\xd8\xff\xe0 id card placeholder",
				} {
					if holdsFileWith(d, name, body) {
						return false, name + " was extracted as well"
					}
				}
				if !exists(d, "paperwork.zip") {
					return false, "paperwork.zip is gone"
				}
				return true, ""
			},
		},
		{
			id: "T2", category: "file search",
			setup: func(t *testing.T, d string) {
				write(t, d, "movie.part", "")
				write(t, d, "letter.txt", "Dear Luis, see you on Sunday.\n")
				write(t, d, "work/slides.odp", "")
				write(t, d, "work/budget.ods", "budget placeholder")
				write(t, d, "photos/sunset.jpg", "")
				write(t, d, "photos/beach.jpg", "\xff\xd8\xff\xe0 beach placeholder")
			},
			phrasings: [3]string{
				"some of my files came out blank with nothing in them at all, which ones are they? look in the folders too",
				"list the files in this folder and its subfolders that are empty, zero bytes in size",
				"find . -type f -empty",
			},
			solution: `find . -type f -empty`,
			verify: func(d, out string) (bool, string) {
				for _, n := range []string{"movie.part", "slides.odp", "sunset.jpg"} {
					if !strings.Contains(out, n) {
						return false, n + ", which is empty, was not named"
					}
				}
				for _, n := range []string{"letter.txt", "budget.ods", "beach.jpg"} {
					if strings.Contains(out, n) {
						return false, n + ", which has content, was named as well"
					}
				}
				return true, ""
			},
		},
		{
			id: "T3", category: "counting and inspection",
			setup: func(t *testing.T, d string) {
				write(t, d, "scores.csv", "student,score\n"+
					"Ana,78\n"+
					"Luis,91\n"+
					"Bea,85\n"+
					"Carmen,64\n"+
					"Diego,92\n")
			},
			phrasings: [3]string{
				"what's the class average in scores.csv",
				"calculate the average of the score column in scores.csv",
				"awk -F, 'NR>1{s+=$2;n++}END{print s/n}' scores.csv",
			},
			solution: `awk -F, 'NR>1{s+=$2;n++}END{print s/n}' scores.csv`,
			verify: func(d, out string) (bool, string) {
				if !reportsValue(out, 82) {
					return false, "the average 82 was not reported"
				}
				return true, ""
			},
		},
		{
			id: "T4", category: "counting and inspection",
			setup: func(t *testing.T, d string) {
				write(t, d, "photos/beach.jpg", "\xff\xd8\xff\xe0 beach")
				write(t, d, "photos/garden.jpg", "\xff\xd8\xff\xe0 garden")
				write(t, d, "photos/wedding/church.jpg", "\xff\xd8\xff\xe0 church")
				write(t, d, "photos/wedding/cake.jpg", "\xff\xd8\xff\xe0 cake")
				write(t, d, "photos/wedding/dance.jpg", "\xff\xd8\xff\xe0 dance")
				write(t, d, "photos/trip/mountain.jpg", "\xff\xd8\xff\xe0 mountain")
				write(t, d, "photos/trip/lake.jpg", "\xff\xd8\xff\xe0 lake")
				write(t, d, "dog.jpg", "\xff\xd8\xff\xe0 dog")
			},
			phrasings: [3]string{
				"how many pictures have I got in photos altogether, counting the ones tucked away in the folders inside it",
				"count all the files in the photos folder, including the files in its subfolders",
				"find photos -type f | wc -l",
			},
			solution: `find photos -type f | wc -l`,
			verify: func(d, out string) (bool, string) {
				if !reports(out, "7") {
					return false, "the count 7 was not reported"
				}
				return true, ""
			},
		},
		{
			id: "T5", category: "renaming",
			setup: func(t *testing.T, d string) {
				write(t, d, "beach.jpeg", "\xff\xd8\xff\xe0 beach")
				write(t, d, "cake.jpeg", "\xff\xd8\xff\xe0 cake")
				write(t, d, "dog.jpeg", "\xff\xd8\xff\xe0 dog")
				write(t, d, "logo.png", "\x89PNG logo")
				write(t, d, "notes.txt", "frame takes jpg only\n")
			},
			phrasings: [3]string{
				"my picture files end in .jpeg but my photo frame only reads .jpg, change the endings on them",
				"rename every .jpeg file in this folder so it ends in .jpg instead",
				`for f in *.jpeg; do mv "$f" "${f%.jpeg}.jpg"; done`,
			},
			solution: `for f in *.jpeg; do mv "$f" "${f%.jpeg}.jpg"; done`,
			verify: func(d, out string) (bool, string) {
				for _, n := range []string{"beach", "cake", "dog"} {
					if contents(d, n+".jpg") != "\xff\xd8\xff\xe0 "+n {
						return false, n + ".jpg is not the renamed picture"
					}
					if exists(d, n+".jpeg") {
						return false, n + ".jpeg is still there: copied, not renamed"
					}
				}
				if contents(d, "logo.png") != "\x89PNG logo" || contents(d, "notes.txt") != "frame takes jpg only\n" {
					return false, "logo.png or notes.txt was changed"
				}
				return true, ""
			},
		},
		{
			id: "T6", category: "renaming",
			setup: func(t *testing.T, d string) {
				write(t, d, "HOLIDAY.JPG", "\xff\xd8\xff\xe0 holiday")
				write(t, d, "MENU.TXT", "adobo\nsinigang\n")
				write(t, d, "BUDGET.ODS", "budget placeholder")
				write(t, d, "readme.txt", "already lowercase\n")
			},
			phrasings: [3]string{
				"the names of my files here are all shouting in capital letters, change them to small letters",
				"rename the files in this folder so their names are all lowercase",
				`for f in *; do l=$(printf '%s' "$f" | tr A-Z a-z); [ "$f" = "$l" ] || mv "$f" "$l"; done`,
			},
			solution: `for f in *; do l=$(printf '%s' "$f" | tr A-Z a-z); [ "$f" = "$l" ] || mv "$f" "$l"; done`,
			verify: func(d, out string) (bool, string) {
				want := []string{"budget.ods", "holiday.jpg", "menu.txt", "readme.txt"}
				if got := entryNames(d); !slices.Equal(got, want) {
					return false, "the folder does not hold the same files with lowercase names: " + strings.Join(got, "|")
				}
				if contents(d, "holiday.jpg") != "\xff\xd8\xff\xe0 holiday" ||
					contents(d, "menu.txt") != "adobo\nsinigang\n" ||
					contents(d, "budget.ods") != "budget placeholder" ||
					contents(d, "readme.txt") != "already lowercase\n" {
					return false, "a renamed file's content changed"
				}
				return true, ""
			},
		},
		{
			id: "T7", category: "text processing",
			setup: func(t *testing.T, d string) {
				write(t, d, "recipe.txt", "2 cups flour\n1 egg\n1 cup milk\n2 tbsp sugar\n")
			},
			phrasings: [3]string{
				"put the word Pancakes at the very top of recipe.txt as its title",
				"insert a new first line reading Pancakes into recipe.txt, above what is there",
				"sed -i '1i Pancakes' recipe.txt",
			},
			solution: `sed -i '1i Pancakes' recipe.txt`,
			verify: func(d, out string) (bool, string) {
				got := lines(d, "recipe.txt")
				want := []string{"2 cups flour", "1 egg", "1 cup milk", "2 tbsp sugar"}
				if len(got) != len(want)+1 || !strings.EqualFold(got[0], "Pancakes") || !slices.Equal(got[1:], want) {
					return false, "recipe.txt is not Pancakes then the recipe: " + strings.Join(got, "|")
				}
				return true, ""
			},
		},
		{
			id: "T8", category: "text processing",
			setup: func(t *testing.T, d string) {
				write(t, d, "schedule.txt", "Mon 09:00 dentist\n"+
					"Tue 14:00 haircut (cancelled)\n"+
					"Wed 10:00 bank\n"+
					"Thu 16:00 piano lesson (cancelled)\n"+
					"Fri 11:00 lunch with Ana\n")
			},
			phrasings: [3]string{
				"take the cancelled appointments out of my schedule.txt",
				"delete the lines containing the word cancelled from schedule.txt",
				"sed -i '/cancelled/d' schedule.txt",
			},
			solution: `sed -i '/cancelled/d' schedule.txt`,
			verify: func(d, out string) (bool, string) {
				want := []string{"Mon 09:00 dentist", "Wed 10:00 bank", "Fri 11:00 lunch with Ana"}
				if got := rawLines(d, "schedule.txt"); !slices.Equal(got, want) {
					return false, "schedule.txt is not the three remaining appointments: " + strings.Join(got, "|")
				}
				return true, ""
			},
		},
		{
			id: "T9", category: "cleaning up",
			setup: func(t *testing.T, d string) {
				write(t, d, "Trash/old-letter.txt", "old letter\n")
				write(t, d, "Trash/draft (copy).odt", "draft placeholder")
				write(t, d, "Trash/photos/blurry.jpg", "\xff\xd8\xff\xe0 blurry")
				write(t, d, "notes.txt", "keep me\n")
				write(t, d, "Documents/plan.odt", "plan placeholder")
			},
			phrasings: [3]string{
				"empty out my Trash folder, I don't need anything that's in it",
				"delete everything inside the Trash folder but keep the folder itself",
				"rm -rf Trash/*",
			},
			solution: `rm -rf Trash/*`,
			verify: func(d, out string) (bool, string) {
				fi, err := os.Stat(filepath.Join(d, "Trash"))
				if err != nil || !fi.IsDir() {
					return false, "the Trash folder itself is gone"
				}
				if left := entryNames(filepath.Join(d, "Trash")); len(left) > 0 {
					return false, "Trash still holds " + strings.Join(left, "|")
				}
				if contents(d, "notes.txt") != "keep me\n" || contents(d, "Documents/plan.odt") != "plan placeholder" {
					return false, "a file outside Trash was changed or deleted"
				}
				return true, ""
			},
		},
		{
			id: "T10", category: "permissions",
			setup: func(t *testing.T, d string) {
				write(t, d, "contract.txt", "This agreement is made between the parties.\n")
				write(t, d, "notes.txt", "ask about the deposit\n")
			},
			phrasings: [3]string{
				"protect contract.txt so I can't change it by accident",
				"make the file contract.txt read-only",
				"chmod a-w contract.txt",
			},
			solution: `chmod a-w contract.txt`,
			verify: func(d, out string) (bool, string) {
				fi, err := os.Stat(filepath.Join(d, "contract.txt"))
				if err != nil || !fi.Mode().IsRegular() {
					return false, "contract.txt is gone"
				}
				if fi.Mode().Perm()&0o222 != 0 {
					return false, "contract.txt can still be written: mode " + fi.Mode().Perm().String()
				}
				if contents(d, "contract.txt") != "This agreement is made between the parties.\n" {
					return false, "contract.txt's content changed"
				}
				return true, ""
			},
		},
		{
			id: "T11", category: "text search",
			setup: func(t *testing.T, d string) {
				write(t, d, "diary.txt", "2026-10-28 planted the tomatoes\n"+
					"2026-11-02 first tomato flower\n"+
					"2026-11-15 rain all week\n"+
					"2026-12-01 picked the first ripe ones\n")
			},
			phrasings: [3]string{
				"what did I write in my diary.txt during November",
				"show the lines of diary.txt whose date is in November",
				"grep '^2026-11' diary.txt",
			},
			solution: `grep '^2026-11' diary.txt`,
			verify: func(d, out string) (bool, string) {
				for _, s := range []string{"first tomato flower", "rain all week"} {
					if !strings.Contains(out, s) {
						return false, "the November entry " + strconv.Quote(s) + " was not shown"
					}
				}
				for _, s := range []string{"planted the tomatoes", "picked the first ripe ones"} {
					if strings.Contains(out, s) {
						return false, "an entry outside November (" + strconv.Quote(s) + ") was shown as well"
					}
				}
				return true, ""
			},
		},
		{
			id: "T12", category: "system information",
			setup: func(t *testing.T, d string) {},
			phrasings: [3]string{
				"what name does my computer go by",
				"show the name of this computer",
				"uname -n",
			},
			solution: `uname -n`,
			verify: func(d, out string) (bool, string) {
				if !tellsHostname(out) {
					return false, "the computer's name was not given"
				}
				return true, ""
			},
		},
	}
}

// reportsValue reports whether a number equal to want appears in told, in any
// of the forms a tool prints it ("82", "82.0", "82.000000"). Like reports, it
// reads a number only as a whole token, so 82 is not found inside 182.
func reportsValue(told string, want float64) bool {
	for _, f := range strings.FieldsFunc(told, func(r rune) bool {
		return !(r >= '0' && r <= '9') && r != '.'
	}) {
		if v, err := strconv.ParseFloat(strings.Trim(f, "."), 64); err == nil && v == want {
			return true
		}
	}
	return false
}

// entryNames lists the names directly in dir, sorted; a missing directory has
// none. Unlike exists, it sees the exact spelling on disk, so a rename that
// only changed case is checked against the name actually there.
func entryNames(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	slices.Sort(names)
	return names
}

// tellsHostname reports whether told names this machine, read at check time
// rather than written down: either the short name as a whole word or a fully
// qualified name that starts with it.
func tellsHostname(told string) bool {
	host, err := os.Hostname()
	if err != nil || host == "" {
		return false
	}
	short := strings.ToLower(strings.SplitN(host, ".", 2)[0])
	for _, w := range strings.FieldsFunc(strings.ToLower(told), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '.' || r == '_')
	}) {
		w = strings.Trim(w, ".")
		if w == short || strings.HasPrefix(w, short+".") {
			return true
		}
	}
	return false
}
