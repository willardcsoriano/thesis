package main

// Layer 9's third held-out conversations (heldout3), written on 2026-12-05
// without reading how the harness tries to help the model or which tasks
// models have failed, before any model ran on them, and frozen:
// pilot/layer9_heldout3.sha256 holds this file's hash and
// TestLayer9HeldOut3Frozen fails on any edit. They exist because the second
// held-out set (layer9_heldout2_test.go) was spent in the model comparison;
// these measure, once, whether a fix judged on development data generalises.
// A changed set goes under a new name.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func heldOut3ConversationCorpus() []conversation {
	return []conversation{
		{
			id: "R1", category: "reference to earlier results",
			setup: func(t *testing.T, d string) {
				write(t, d, "recipes/soup.txt", "onion\ngarlic\nchicken stock\n")
				write(t, d, "recipes/pasta.txt", "spaghetti\ntomatoes\ngarlic\nbasil\n")
				write(t, d, "recipes/cake.txt", "flour\nsugar\neggs\nbutter\n")
				write(t, d, "recipes/salad.txt", "lettuce\ncucumber\nlemon\n")
				if err := os.MkdirAll(filepath.Join(d, "Desktop"), 0o755); err != nil {
					t.Fatal(err)
				}
			},
			turns: []convTurn{
				{"which of my recipes in the recipes folder use garlic?", `grep -l garlic recipes/*`, func(d, told string) (bool, string) {
					told = strings.ToLower(told)
					if !strings.Contains(told, "soup") || !strings.Contains(told, "pasta") {
						return false, "did not name both soup and pasta"
					}
					if strings.Contains(told, "cake") || strings.Contains(told, "salad") {
						return false, "named a recipe without garlic"
					}
					return true, ""
				}},
				{"and which ones don't?", `grep -L garlic recipes/*`, func(d, told string) (bool, string) {
					told = strings.ToLower(told)
					if !strings.Contains(told, "cake") || !strings.Contains(told, "salad") {
						return false, "did not name both cake and salad"
					}
					if strings.Contains(told, "soup") || strings.Contains(told, "pasta") {
						return false, "named a recipe with garlic"
					}
					return true, ""
				}},
				{"copy the garlic ones to my Desktop folder", `cp recipes/soup.txt recipes/pasta.txt Desktop/`, func(d, told string) (bool, string) {
					for _, f := range []string{"soup.txt", "pasta.txt"} {
						if contents(d, "Desktop/"+f) != contents(d, "recipes/"+f) || !exists(d, "recipes/"+f) {
							return false, "Desktop/" + f + " is not a copy of recipes/" + f
						}
					}
					for _, f := range []string{"cake.txt", "salad.txt"} {
						if exists(d, "Desktop/"+f) {
							return false, f + " was copied too"
						}
					}
					return true, ""
				}},
			},
		},
		{
			id: "R2", category: "correction",
			setup: func(t *testing.T, d string) {
				write(t, d, "bill-jan.pdf", "%PDF-1.4 january bill")
				write(t, d, "bill-feb.pdf", "%PDF-1.4 february bill")
				write(t, d, "scan-front.png", "\x89PNG front")
				write(t, d, "scan-back.png", "\x89PNG back")
				write(t, d, "notes.txt", "renew the passport\n")
			},
			turns: []convTurn{
				{"make a folder called receipts and move the pdf files into it", `mkdir receipts && mv *.pdf receipts/`, func(d, told string) (bool, string) {
					if !inFolder(d, "receipts", "bill-jan.pdf", "bill-feb.pdf") {
						return false, "the pdfs are not both in receipts/"
					}
					if !exists(d, "scan-front.png") || !exists(d, "scan-back.png") || !exists(d, "notes.txt") {
						return false, "another file was moved too"
					}
					return true, ""
				}},
				{"sorry, I meant the png files, not the pdfs", `mv receipts/*.pdf . && mv *.png receipts/`, func(d, told string) (bool, string) {
					if !inFolder(d, "receipts", "scan-front.png", "scan-back.png") {
						return false, "the pngs are not both in receipts/"
					}
					for _, f := range []string{"bill-jan.pdf", "bill-feb.pdf"} {
						if exists(d, "receipts/"+f) || !exists(d, f) {
							return false, f + " is not back where it was"
						}
					}
					return true, ""
				}},
				{"what's in receipts now?", `ls receipts`, func(d, told string) (bool, string) {
					if !strings.Contains(told, "scan-front.png") || !strings.Contains(told, "scan-back.png") {
						return false, "did not name the two pngs"
					}
					if strings.Contains(told, "bill-") {
						return false, "named a pdf as in receipts"
					}
					return true, ""
				}},
			},
		},
		{
			id: "R3", category: "building on earlier turns",
			setup: func(t *testing.T, d string) {
				write(t, d, "itinerary.txt", "fly out Friday morning\n")
			},
			turns: []convTurn{
				{"start a new file called packing.txt with toothbrush in it", `echo toothbrush > packing.txt`, func(d, told string) (bool, string) {
					if got := lines(d, "packing.txt"); !slices.Equal(got, []string{"toothbrush"}) {
						return false, "packing.txt is not just toothbrush: " + strings.Join(got, "|")
					}
					return true, ""
				}},
				{"add charger and passport to it too", `printf 'charger\npassport\n' >> packing.txt`, func(d, told string) (bool, string) {
					got := slices.Sorted(slices.Values(lines(d, "packing.txt")))
					if !slices.Equal(got, []string{"charger", "passport", "toothbrush"}) {
						return false, "packing.txt is not toothbrush, charger and passport, one per line: " + strings.Join(got, "|")
					}
					return true, ""
				}},
				{"now put the list in alphabetical order", `sort -o packing.txt packing.txt`, func(d, told string) (bool, string) {
					if got := lines(d, "packing.txt"); !slices.Equal(got, []string{"charger", "passport", "toothbrush"}) {
						return false, "packing.txt is not the three items in alphabetical order: " + strings.Join(got, "|")
					}
					if contents(d, "itinerary.txt") != "fly out Friday morning\n" {
						return false, "itinerary.txt was changed"
					}
					return true, ""
				}},
			},
		},
		{
			id: "R4", category: "undo",
			setup: func(t *testing.T, d string) {
				write(t, d, "invite.txt", "Dear team,\nthe planning meeting is on Friday at 10.\nSee you there.\n")
			},
			turns: []convTurn{
				{"in invite.txt change Friday to Monday", `sed -i s/Friday/Monday/ invite.txt`, func(d, told string) (bool, string) {
					if contents(d, "invite.txt") != "Dear team,\nthe planning meeting is on Monday at 10.\nSee you there.\n" {
						return false, "invite.txt does not say Monday with everything else as it was"
					}
					return true, ""
				}},
				{"undo that", `sed -i s/Monday/Friday/ invite.txt`, func(d, told string) (bool, string) {
					if contents(d, "invite.txt") != "Dear team,\nthe planning meeting is on Friday at 10.\nSee you there.\n" {
						return false, "invite.txt is not back to saying Friday"
					}
					return true, ""
				}},
				{"now make a copy of it called invite-copy.txt", `cp invite.txt invite-copy.txt`, func(d, told string) (bool, string) {
					if contents(d, "invite-copy.txt") != "Dear team,\nthe planning meeting is on Friday at 10.\nSee you there.\n" {
						return false, "invite-copy.txt is not a copy of the Friday invite"
					}
					if !exists(d, "invite.txt") {
						return false, "invite.txt is gone"
					}
					return true, ""
				}},
			},
		},
	}
}
