## Overview

This directory holds the ethics application for the validation study: what the Mapúa University – Makati review requires, and where each part of the package comes from. Nothing that involves participants, including recruitment and the pilot, starts before approval (#145). The paper's appendices are the source of every instrument; this directory assembles them into a package and adds what the paper does not contain. Page numbers are printed pages of the current build (`thesis 2/consolidated/text/`).

## Table of Contents

- [Overview](#overview)
- [What the review requires](#what-the-review-requires)
- [The package, item by item](#the-package-item-by-item)
- [Open questions](#open-questions)

## What the review requires

Mapúa publishes almost nothing about its ethics review. Each requirement below is marked with how it was established.

- **Verified (official Mapúa):** the application is the Microsoft Form *Application for Ethical Approval of a Research Project*, FM-RS-33-00, listed under "MS-Form DRIVE" on the student downloads page (`https://www.mapua.edu.ph/Mapua/services-downloadable/?download_tab=ms-form-drive-download&service_tab=students`, checked 2026-12-02). The form needs a Mapúa login, so its fields and required attachments are **unverified** until a team member opens it.
- **Verified (official Mapúa):** the AY 2025–2026 Academic Handbook states that research complies with Republic Act No. 10173, the Data Privacy Act of 2012, and lists invasion of data privacy as an academic integrity infraction. It describes no ethics review procedure.
- **Verified (national law):** RA 10173 allows processing on the basis of consent (Sec. 12(a)) and further processing for research with adequate safeguards (Sec. 11(f)). Chapter 3, Section 2.5 (pp. 84–86) already relies on consent as the basis.
- **Unverified:** the 2022 National Ethical Guidelines for Research Involving Human Participants (PHREB) define exempt, expedited and full review. Their submission checklist and which category this study falls into were not read; the official PDF could not be fetched from this machine.
- **Unverified (other Philippine universities, not Mapúa):** a typical student submission holds the protocol, the informed consent form, every data-collection instrument, the researchers' CVs, and a translated consent form where participants may not read English.
- **Not found:** Mapúa's review categories, turnaround time, fees, and whether Makati has a committee separate from Intramuros.

## The package, item by item

| Item | Source | State |
|---|---|---|
| Application form FM-RS-33-00 | Mapúa MS Form | To fill in; fields unknown until opened |
| Protocol (study design, sampling, procedure, risks) | Chapter 3: Sections 1.2 (sampling and recruitment, p. 63), 1.4, 1.5, 2.4 (session procedure, p. 83), 2.5 (ethics, pp. 84–86) | Exists as chapter text; to be extracted into a protocol document once the form's format is known |
| Participant information sheet | Appendix I (p. 168) | Drafted |
| Informed consent form | Appendix J (p. 171) | Drafted |
| Screening consent and questionnaire | Appendix H (p. 166), consent paragraph before Part 1 | Drafted |
| Task suite | Appendix G (p. 162) | Drafted |
| SUS questionnaire | Appendix E (p. 160) | Drafted |
| NASA-TLX questionnaire | Appendix F (p. 161) | Drafted |
| Session facilitator checklist | Appendix K (p. 173) | Drafted |
| Task prompt sheet | Appendix G's tasks, as printed for participants | Missing |
| Semi-structured interview guide | Topics only, in Section 2.4 step 6 (p. 84) | Missing |
| Debrief script | Outline only, in Section 2.4 step 7 (p. 84) | Missing |
| Data-handling policy | Rules stated in Section 2.5 (pp. 84–86): pseudonymization, 14-day withdrawal window, recordings destroyed within 90 days | Missing as a standalone document; the rules exist |
| Recruitment announcement | Section 1.2 (p. 63) says recruitment is through university channels | Missing |
| Command-replay scoring | Instrument for the study's primary outcome (D57): participants' logged commands are replayed in a sandbox and scored for silent loss, verified restoration and needless confirmation. It reads only the pseudonymous session logs the consent form already covers | To be built (`docs/scope.md`, "Command replay and scoring") |
| Researchers' CVs | None | Missing; holds names, so kept outside git |

Participants are Windows-primary users recruited on campus (D57), so the screening questionnaire excludes other primary OSes and the recruitment announcement says so; macOS and Linux users are a stated limitation. The study runs on two rented machines, SynapseOS and Windows 11 (D55).

The scope of the study, and so of this package, waits on the adviser's answer to #145 step 2. A smaller study changes the protocol, the sample size and the task suite, not the list of documents.

## Open questions

- Which office receives FM-RS-33-00, and does it publish a protocol or consent template the package must use? A team member with a Mapúa login can open the form; the adviser or the School of IT can name the office.
- Is a Filipino translation of the information sheet and consent form expected for the novice group?
