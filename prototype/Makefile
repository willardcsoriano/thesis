.PHONY: build test test-gated gitsentinel run task cli repl scratch tui tui-scratch undo ollama-serve ollama-serve-bg ollama-pull ollama-status pilot pilot3 clean ci fmt-check vet corpus4 round4 probecheck deps-check deps-hoard manualtest

# Falls back to the user-local toolchain (no sudo required) if `go` isn't
# already on PATH — see ../setup.md.
GO := $(shell command -v go 2>/dev/null || echo $(HOME)/.local/go/bin/go)

# The system Ollama service listens on the default port. If something else holds 11434
# (a VS Code utility process once did), run `OLLAMA_PORT=11435 make ollama-serve-bg` and use the same
# OLLAMA_PORT for the other targets.
OLLAMA_PORT ?= 11434
export SYNAPSE_OLLAMA ?= http://127.0.0.1:$(OLLAMA_PORT)

build:
	$(GO) build -o bin/synapse ./cmd/synapse

test:
	$(GO) test ./...

# Built-in sample suite (8 tasks, propose-only — no filesystem changes).
# The agent is homed in the directory it is launched from: it tells the model that
# is the working directory and runs every command there. RUNDIR is where the
# session starts. It defaults to wherever make was invoked, and the root Makefile
# passes its own directory through, so `make tui` from the repo root starts in the
# repo root rather than in prototype/. Override with RUNDIR=/some/folder.
RUNDIR ?= $(CURDIR)
SYNAPSE = "$(CURDIR)/bin/synapse"

# Not a fourth interface mode — the built-in 8-task sample suite, propose-only
# (no filesystem changes, no classification, no execution). A quality smoke
# test, not something a user runs to get work done; see cli/repl/tui for that.
run: build
	cd "$(RUNDIR)" && $(SYNAPSE) demo

# One ad-hoc task, e.g. make task TASK="find the 10 largest files under /var/log"
# — this is CLI mode (D19); `cli` is the same target under that mode's own name,
# since a target named only `task` doesn't read as "the CLI mode" to someone
# going by the mode names in interface-modes.md.
task: build
	@if [ -z "$(TASK)" ]; then \
		echo "Usage: make task TASK=\"<what you want done>\" (or: make cli TASK=\"...\")"; \
		exit 1; \
	fi
	cd "$(RUNDIR)" && $(SYNAPSE) run -- "$(TASK)"

cli: task

repl: build
	cd "$(RUNDIR)" && $(SYNAPSE) repl

# Scratch mode (D43): REPL's persistent, plain-text loop with no memory
# between tasks — each one starts fresh, disposable, nothing to compact or
# forget.
scratch: build
	cd "$(RUNDIR)" && $(SYNAPSE) scratch

tui: build
	cd "$(RUNDIR)" && $(SYNAPSE) tui

# The TUI, in scratch mode (D44): same interface, same confirmation gate,
# Ctrl+O, and neat mode — no memory between tasks.
tui-scratch: build
	cd "$(RUNDIR)" && $(SYNAPSE) tui scratch

undo: build
	./bin/synapse undo

# Runs in the foreground on OLLAMA_PORT, like `ollama serve` normally would.
ollama-serve:
	OLLAMA_HOST=127.0.0.1:$(OLLAMA_PORT) ollama serve

# Same, but detached — logs to /tmp so it survives closing this terminal.
ollama-serve-bg:
	OLLAMA_HOST=127.0.0.1:$(OLLAMA_PORT) nohup ollama serve > /tmp/synapse-ollama.log 2>&1 &
	@echo "started in background, logging to /tmp/synapse-ollama.log"

ollama-pull:
	OLLAMA_HOST=127.0.0.1:$(OLLAMA_PORT) ollama pull qwen2.5-coder:3b

ollama-status:
	@curl -s -m 3 http://127.0.0.1:$(OLLAMA_PORT)/api/tags && echo || echo "not reachable on port $(OLLAMA_PORT)"

# Re-runs the list-vs-need pilot (docs/algorithms.md, "Pilot"). Verifies the frozen
# corpus hash first, so an edited corpus fails loudly instead of quietly changing results.
pilot:
	cd pilot && sha256sum -c corpus.sha256
	$(GO) run ./cmd/listpilot pilot/corpus.jsonl > pilot/classifier_out.jsonl
	python3 pilot/analyze.py pilot/corpus.jsonl pilot/classifier_out.jsonl | tee pilot/results.txt

# The held-out round: verifies the corpus hash and that the analyser is still the frozen one.
pilot3:
	cd pilot && sha256sum -c corpus3.sha256
	python3 -c "import hashlib,pathlib,sys; h=hashlib.sha256(); [h.update(f.read_bytes()) for f in sorted(pathlib.Path('internal/effects').glob('*.go')) if not f.name.endswith('_test.go')]; want=open('pilot/analyser_frozen.sha256').read().strip(); sys.exit(0 if h.hexdigest()==want else 'analyser changed since it was frozen')"
	$(GO) run ./cmd/listpilot pilot/corpus3.jsonl > pilot/classifier_out3.jsonl
	python3 pilot/analyze.py pilot/corpus3.jsonl pilot/classifier_out3.jsonl > pilot/results_round3.txt

clean:
	rm -rf bin

# Sandboxed execute-and-diff proof that the effects capture plan restores the prior state.
# Output is kept in pilot/recovery_results.txt.
.PHONY: recoverycheck recovery5
# A failed run (no sandbox: exit 2; a case the sandbox failed: exit 3) leaves
# the kept result as it was and fails the target.
recoverycheck:
	$(GO) run ./cmd/recoverycheck pilot/corpus2.jsonl > pilot/recovery_results.txt.new; s=$$?; cat pilot/recovery_results.txt.new; \
	  if [ $$s -eq 0 ]; then mv pilot/recovery_results.txt.new pilot/recovery_results.txt; else rm -f pilot/recovery_results.txt.new; exit $$s; fi

# One command for "is everything still green": formatting, vet, tests. CI runs this.
fmt-check:
	@out=$$($(GO)fmt -l cmd internal 2>/dev/null || gofmt -l cmd internal); if [ -n "$$out" ]; then echo "not gofmt-clean:"; echo "$$out"; exit 1; fi

# The live tests run only against a model server, so ci never runs them; vet
# still compiles them, or a name clash with an untagged file goes unseen.
vet:
	$(GO) vet ./...
	$(GO) vet -tags live ./...

ci: fmt-check vet test-gated cover-check bench-sandbox-check tools-check

# The rented-box scripts that read results: what they report and keep is the
# evidence for the live layers and the tier timings, so their self-tests run
# with everything else. strip_metadata.py also checks that no tracked document
# names a person in its metadata (#195), the backstop for commits made without
# .githooks/pre-commit. drive_tui.py's screen replay is what the manual TUI
# check is read from (#209), so it is checked here too. The selftests run under
# the git sentinel (see test-gated); --check does not, since it reads the
# repository's own index. agent-study/test.sh runs the study machine's setup
# and preflight against fake tools, and checks the typed-key step with tmux,
# which it skips without and fails then under SYNAPSE_REQUIRE_SANDBOX=1.
.PHONY: tools-check
tools-check: gitsentinel
	$(SENTINEL) python3 ../tools/layer-box/compare_aids.py --selftest
	$(SENTINEL) python3 ../tools/rent/keep.py --selftest
	$(SENTINEL) bash ../tools/rent/test.sh
	$(SENTINEL) python3 pilot/parallel_rc.py --selftest
	$(SENTINEL) python3 pilot/stats.py --selftest
	$(SENTINEL) python3 ../tools/verify-box/groups.py --selftest
	$(SENTINEL) python3 -I ../tools/agent-study/tasks.py --selftest
	$(SENTINEL) bash ../tools/agent-study/test.sh
	$(SENTINEL) python3 manual-tests/drive_tui.py --selftest
	$(SENTINEL) python3 -I ../tools/strip_metadata.py --selftest
	cd .. && python3 -I tools/strip_metadata.py --check

# model-bench.sh's sandbox: hostile commands (~, $$HOME, bare cd, ~user, an
# absolute path, XDG and TMPDIR) must not reach the operator's home. Runs inside
# a throwaway containment, so a broken sandbox never touches the real home.
# Skips without bubblewrap, and fails then under SYNAPSE_REQUIRE_SANDBOX=1.
.PHONY: bench-sandbox-check
bench-sandbox-check: gitsentinel
	$(SENTINEL) bash manual-tests/bench-sandbox_test.sh

# The tests, under the race detector (#228), through the skip gate: go test counts a skip as a pass, so a
# host without a working sandbox would pass having run none of the sandbox
# tests. cmd/skipgate fails on any failure and on any skip that
# ci-allowed-skips.txt does not name with its reason. Set
# SYNAPSE_REQUIRE_SANDBOX=1 (CI does) to make a missing sandbox tool a
# failure at the test itself.
# The suite runs under cmd/gitsentinel, with GIT_DIR and GIT_INDEX_FILE
# exported as git exports them to a linked worktree's hooks, naming a
# throwaway repository's worktree: a test whose git used them instead of its
# own throwaway repository changes that one, and the run fails (#270). So do
# the selftests in tools-check and bench-sandbox-check.
# -timeout: go test stops a package after 10 minutes by default, and
# cmd/synapse under the race detector takes about that long (597s alone and
# past 600s in a full run, 2026-12-28, #573). 20m still stops a hung test.
SENTINEL := bin/gitsentinel
.PHONY: gitsentinel
gitsentinel:
	@mkdir -p bin
	@$(GO) build -o $(SENTINEL) ./cmd/gitsentinel

.PHONY: test-gated
test-gated: gitsentinel
	@$(SENTINEL) $(GO) test -race -timeout 20m -json ./... > bin/test.json; s=$$?; \
	$(GO) run ./cmd/skipgate -allow ci-allowed-skips.txt < bin/test.json || s=1; exit $$s

# The analysis's statement coverage (by the effects and gate tests) may not fall
# below COVER_FLOOR. It was 59% before anyone measured it; see
# docs/recoverability-analysis.md, "Coverage, per part of the algorithm".
COVER_FLOOR ?= 80
.PHONY: cover-check
cover-check:
	@mkdir -p bin
	@$(GO) test -count=1 -coverpkg=./internal/effects -coverprofile=bin/effects.cov ./internal/effects ./internal/gate >/dev/null
	@$(GO) tool cover -func=bin/effects.cov | awk -v floor=$(COVER_FLOOR) '/^total:/ { sub("%", "", $$3); \
		if ($$3 + 0 < floor) { printf "analysis coverage %s%% is below the %s%% floor\n", $$3, floor; exit 1 } \
		printf "analysis coverage %s%% (floor %s%%)\n", $$3, floor }'

# Dependencies. deps-check prints the one install line for anything missing;
# deps-hoard collects the debs, Go modules, toolchain, and models for the image build.
deps-check:
	@bash ../distro/check.sh

deps-hoard:
	bash ../distro/hoard.sh --all

# The automated corpus: ground truth from sandboxed execution, no human labels.
# SEED picks the draw; the same seed gives the same candidates. Round 4 is the
# development corpus; a fresh SEED gives a held-out one.
SEED ?= 20260922
corpus4:
	$(GO) run ./cmd/corpusgen -seed $(SEED) -n 450 -min-c 150 -tn 250 -ext 60 -out pilot/corpus4.jsonl -report pilot/oracle_report4.txt
	cd pilot && sha256sum corpus4.jsonl > corpus4.sha256

round4:
	cd pilot && sha256sum -c corpus4.sha256
	$(GO) run ./cmd/listpilot pilot/corpus4.jsonl > pilot/classifier_out4.jsonl
	python3 pilot/analyze.py pilot/corpus4.jsonl pilot/classifier_out4.jsonl > pilot/results_round4.txt
	@head -60 pilot/results_round4.txt

# The same check on a generated corpus (held-out round 5): only its commands, not the hand-written cases.
recovery5:
	RC_NO_CURATED=1 $(GO) run ./cmd/recoverycheck pilot/corpus5.jsonl > pilot/recovery_results5.txt.new
	mv pilot/recovery_results5.txt.new pilot/recovery_results5.txt
	@sed -n "/^SUMMARY/,/^FAILURES/p" pilot/recovery_results5.txt

# Differential test of composition: compound lines joining fixture commands with
# ;, &&, ||, pipes, !, if, for, while, blocks, and subshells, some on a read-only
# directory so that parts fail. Every line the analysis lets run is executed, undone,
# and compared; any line not restored exactly is a loss neither asked about nor undone.
COMPOSE_SEED ?= 20261015
# Each draw writes to the git-ignored pilot/out/; pilot/compose_results.txt is the curated
# record of the reported draws and is updated by hand.
COMPOSE_N ?= 4000
COMPOSE_OUT ?= pilot/out/compose-$(COMPOSE_SEED)-$(COMPOSE_N)
# The review probes (cmd/probecheck/probes.jsonl): each line runs here and on
# the branch point, is undone and compared. Fails on a file lost with no warning
# that the branch point did not lose. Run it before asking for review.
.PHONY: probecheck
probecheck:
	GO=$(GO) $(GO) run ./cmd/probecheck

.PHONY: composecheck
composecheck:
	@mkdir -p $(dir $(COMPOSE_OUT))
	python3 pilot/make_compose.py $(COMPOSE_SEED) $(COMPOSE_N) > $(COMPOSE_OUT).jsonl
	RC_NO_CURATED=1 GO=$(GO) python3 pilot/parallel_rc.py $(COMPOSE_OUT).jsonl $(COMPOSE_OUT).txt

# The algorithm reference (docs/recoverability-analysis.md): rulemap rewrites its generated
# rule map from the code; algocov prints per-function test coverage of the analysis;
# fuzz runs the read-only-resolver property for FUZZTIME.
FUZZTIME ?= 60s
.PHONY: rulemap algocov fuzz
rulemap:
	UPDATE_DOCS=1 $(GO) test ./internal/effects -run TestCatalogDocIsCurrent -count=1

algocov:
	$(GO) test -count=1 -coverpkg=./internal/effects -coverprofile=bin/effects.cov ./internal/effects ./internal/gate >/dev/null
	$(GO) tool cover -func=bin/effects.cov | sed 's#synapseos/internal/effects/##'

fuzz:
	$(GO) test ./internal/effects -run '^$$' -fuzz FuzzResolversAreReadOnly -fuzztime $(FUZZTIME)

# Hands-on test suite (manualtest/STORIES.md): builds both binaries and resets the
# playground folder the stories clean up and restore. Rerun between stories.
manualtest:
	$(GO) build -o bin/synapse ./cmd/synapse
	$(GO) build -o bin/effexplain ./cmd/effexplain
	bash manualtest/reset-playground.sh
