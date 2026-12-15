"""Keep the fields that name a person out of tracked documents' metadata.

usage: tools/venv/bin/python tools/strip_metadata.py FILE...
       python3 tools/strip_metadata.py --check [--staged]
       python3 tools/strip_metadata.py --selftest

This repository is public, and a document names whoever created it, last saved it, printed
it, commented on it or tracked a change in it. FIELDS below lists where: core and app
properties, comments and revisions in Office files (and in Office files embedded in them);
meta.xml, annotations and changes in OpenDocument files; /Author and the XMP dc:creator in
PDFs, in any revision the file still holds.

FILE... removes the metadata fields, in place, and nothing else. A comment's or a tracked
change's author cannot be removed without breaking the file, so those are reported, to clear
in the application that made it (accept the changes, delete the comments).

- Office and OpenDocument files: every member's content and order are kept, with the same
  compression method and timestamps; only the named elements go.
- PDFs: pypdf rewrites the file, with every page and object cloned and its PDF version kept,
  so no earlier revision is left behind. The layout of the file changes, but not what it
  shows; check a stripped PDF by rendering it (pdftoppm) against the original.

--check fails when any tracked document holds one of the fields, and --staged checks only
what is staged for a commit. .githooks/pre-commit runs it: a global pre-commit hook that
chains to the repository's own (as the owner's does) runs it already, and only a clone
without one enables it with `git config core.hooksPath .githooks`, which would otherwise
hide the global hooks. `make -C prototype ci` checks every tracked file.
A file it cannot read fails too, since it cannot be shown clean, and so does a document type
it has no reader for (UNREAD). The check needs only the standard library and pdfinfo
(poppler-utils).

Every mode prints how many characters a field holds, never its value, so no log of it names
anyone. exiftool cannot write Office files (13.68 lists DOCX and PPTX as read-only), and mat2
needs GObject, Poppler and GdkPixbuf from the system, so neither fits a user-level install
on the dev VM.
"""
import contextlib
import io
import os
import re
import subprocess
import sys
import tempfile
import xml.etree.ElementTree as ET
import zipfile
import zlib
from pathlib import Path
from typing import NamedTuple

OOXML = (".docx", ".pptx", ".xlsx", ".dotx", ".potx", ".xltx", ".docm", ".pptm", ".xlsm")
ODF = (".odt", ".ods", ".odp", ".odg", ".ott", ".ots", ".otp", ".otg")
# Document types with no reader here: tracking one fails the check rather than passing unread.
UNREAD = (".doc", ".dot", ".xls", ".xlt", ".ppt", ".pot", ".pps", ".rtf", ".pages", ".key", ".numbers")

DC = "http://purl.org/dc/elements/1.1/"
CP = "http://schemas.openxmlformats.org/package/2006/metadata/core-properties"
EP = "http://schemas.openxmlformats.org/officeDocument/2006/extended-properties"
W = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
META = "urn:oasis:names:tc:opendocument:xmlns:meta:1.0"
FIX = "tools/venv/bin/python tools/strip_metadata.py"


class Field(NamedTuple):
    label: str
    part: str  # a regex on the member's name; "core" is the core properties part, "xmp" a PDF's packet
    element: str  # local name, or "*" for any element
    ns: str | None = None  # the element's namespace; None for any
    attr: str | None = None  # an attribute's local name; None for the element's text
    attr_ns: str | None = None
    strip: bool = True  # False: cleared by hand, since removing it would break the file


# Namespaced fields were checked against LibreOffice's own output. The PowerPoint and Excel
# comment authors are matched by local name within their parts, whatever the schema version.
FIELDS = {
    "ooxml": [
        Field("dc:creator", "core", "creator", DC),
        Field("cp:lastModifiedBy", "core", "lastModifiedBy", CP),
        Field("Manager", r"^docProps/app\.xml$", "Manager", EP),
        Field("w:author", r"^word/.+\.xml$", "*", attr="author", attr_ns=W, strip=False),
        Field("w:initials", r"^word/.+\.xml$", "*", attr="initials", attr_ns=W, strip=False),
        Field("person author", r"^word/people\.xml$", "person", attr="author", strip=False),
        *[Field(f"comment author {a}", r"^ppt/(commentAuthors|authors)\.xml$", "*", attr=a, strip=False)
          for a in ("name", "initials", "userId")],
        Field("comment author", r"^xl/comments\d*\.xml$", "author", strip=False),
        *[Field(f"person {a}", r"^xl/persons/.+\.xml$", "*", attr=a, strip=False) for a in ("displayName", "userId")],
    ],
    "odf": [
        Field("dc:creator", r"(^|/)meta\.xml$", "creator", DC),
        Field("meta:initial-creator", r"(^|/)meta\.xml$", "initial-creator", META),
        Field("meta:printed-by", r"(^|/)meta\.xml$", "printed-by", META),
        Field("annotation or change dc:creator", r"(^|/)(content|styles)\.xml$", "creator", DC, strip=False),
    ],
    "pdf": [
        Field("dc:creator", "xmp", "creator", DC),
        Field("dc:creator", "xmp", "*", attr="creator", attr_ns=DC),
    ],
}


def kind(name: str) -> str | None:
    low = name.lower()
    for what, exts in (("ooxml", OOXML), ("odf", ODF), ("pdf", (".pdf",)), ("unread", UNREAD)):
        if low.endswith(exts):
            return what
    return None


# Checking: the standard library and pdfinfo only, so a commit hook needs no venv.

def _split(key: str) -> tuple[str | None, str]:
    return tuple(key[1:].split("}", 1)) if key.startswith("{") else (None, key)


def xml_findings(data: bytes, where: str, fields: list[Field]) -> list[str]:
    """Each field that holds text. An element's text includes its descendants', since XMP
    wraps dc:creator's names in rdf:Seq/rdf:li. Raises ET.ParseError on XML that does not parse."""
    found = []
    for elem in ET.fromstring(data).iter():
        ns, local = _split(elem.tag)
        for f in fields:
            if f.element not in ("*", local) or f.ns not in (None, ns):
                continue
            if f.attr is None:
                values = ["".join(elem.itertext())]
            else:
                values = [v for k, v in elem.attrib.items() if _split(k)[1] == f.attr and f.attr_ns in (None, _split(k)[0])]
            found += [f"{where} {f.label} holds {len(v.strip())} characters" for v in values if v.strip()]
    return found


def _core_part(z: zipfile.ZipFile) -> str | None:
    """The core properties part, found through the package relationships, as OPC defines."""
    try:
        rels = z.read("_rels/.rels")
    except KeyError:
        raise zipfile.BadZipFile("no _rels/.rels: not an Office package") from None
    for e in ET.fromstring(rels).iter():
        if e.get("Type", "").endswith("/metadata/core-properties"):
            return e.get("Target", "").lstrip("/")
    return None


def _fields(what: str, name: str, core: str | None) -> list[Field]:
    return [f for f in FIELDS[what] if (name == core if f.part == "core" else re.search(f.part, name))]


def package_findings(data: bytes, what: str, where: str = "") -> list[str]:
    """An Office or OpenDocument package's findings, and those of every package inside it."""
    found = []
    with zipfile.ZipFile(io.BytesIO(data)) as z:
        core = _core_part(z) if what == "ooxml" else None
        for name in z.namelist():
            inner = kind(name)
            if inner in ("ooxml", "odf"):
                found += package_findings(z.read(name), inner, f"{where}{name} > ")
            elif fields := _fields(what, name, core):
                found += xml_findings(z.read(name), where + name, fields)
    return found


_AUTHOR = re.compile(rb"/Author\s*(\((?:\\.|[^\\)])*\)|<[0-9A-Fa-f\s]*>)", re.S)


def _pdf_string(token: bytes) -> bytes:
    """A PDF string's bytes without a byte-order mark, padding or whitespace."""
    body = token[1:-1]
    if token.startswith(b"<"):
        hexdigits = re.sub(rb"\s", b"", body)
        body = bytes.fromhex((hexdigits + b"0" * (len(hexdigits) % 2)).decode())
    for bom in (b"\xfe\xff", b"\xff\xfe", b"\xef\xbb\xbf", rb"\376\377", rb"\377\376"):
        body = body.removeprefix(bom)
    return body.replace(b"\0", b"").strip()


def _blobs(data: bytes):
    """The file's bytes, then every stream that inflates (object streams hold dictionaries)."""
    yield data
    view = memoryview(data)
    for m in re.finditer(rb"stream\r?\n", data):
        try:
            yield zlib.decompressobj().decompress(view[m.end():], 1 << 26)
        except zlib.error:
            continue


def pdf_findings(path: str) -> list[str]:
    """/Author and the XMP dc:creator as pdfinfo reads them, and any /Author string left in
    the bytes, such as in an earlier revision an incremental update superseded."""
    info = subprocess.run(["pdfinfo", "-enc", "UTF-8", path], capture_output=True, check=True).stdout
    found = []
    for line in info.decode("utf-8", "replace").splitlines():
        if line.startswith("Author:") and line[7:].strip():
            found.append(f"/Author holds {len(line[7:].strip())} characters")
    meta = subprocess.run(["pdfinfo", "-meta", path], capture_output=True, check=True).stdout
    if meta.strip():
        found += xml_findings(meta, "XMP", FIELDS["pdf"])
    with open(path, "rb") as f:
        for blob in _blobs(f.read()):
            for m in _AUTHOR.finditer(blob):
                if n := len(_pdf_string(m.group(1))):
                    found.append(f"an /Author string in the file's bytes holds {n} bytes")
    return found


def findings(path: str, what: str) -> list[str]:
    if what == "unread":
        raise ValueError("no reader for this document type")
    if what == "pdf":
        return pdf_findings(path)
    with open(path, "rb") as f:
        return package_findings(f.read(), what)


def check(staged: bool, repo: str = ".") -> int:
    """Checks every tracked document, or only the staged ones. Returns the exit status."""
    git = ["git", "-C", repo]
    git += ["diff", "--cached", "--name-only", "-z", "--diff-filter=ACMR"] if staged else ["ls-files", "-z"]
    names = [n for n in subprocess.run(git, capture_output=True, check=True).stdout.decode().split("\0") if n]
    counts = {"ooxml": 0, "odf": 0, "pdf": 0, "unread": 0}
    bad = 0
    with tempfile.TemporaryDirectory() as tmp:
        for name in names:
            what = kind(name)
            if what is None:
                continue
            counts[what] += 1
            path = os.path.join(repo, name)
            if staged:
                # The staged blob, not the working tree, is what the commit records.
                path = os.path.join(tmp, "staged" + Path(name).suffix)
                with open(path, "wb") as f:
                    f.write(subprocess.run(["git", "-C", repo, "cat-file", "blob", f":{name}"], capture_output=True, check=True).stdout)
            try:
                found = findings(path, what)
            except (OSError, ValueError, zipfile.BadZipFile, ET.ParseError, subprocess.CalledProcessError) as e:
                print(f"{name}: cannot read its metadata ({e.__class__.__name__}), so it cannot be shown clean", file=sys.stderr)
                bad += 1
                continue
            for f in found:
                print(f'{name}: {f}; remove it with {FIX} "{name}"', file=sys.stderr)
                bad += 1
    # A scan of every tracked file that found nothing to check would pass vacuously.
    if not staged and not (counts["ooxml"] and counts["pdf"]):
        print(f"checked {counts['ooxml']} Office files and {counts['pdf']} PDFs; the repository tracks both", file=sys.stderr)
        return 1
    return 1 if bad else 0


# Stripping. The XML is edited as text, which keeps its prefixes, header and padding as they
# were; anything these patterns miss still fails the namespace-aware check above.

def _prefixes(text: str, uri: str) -> list[str]:
    found = re.findall(r'xmlns:([\w.-]+)\s*=\s*["\']%s["\']' % re.escape(uri), text)
    if re.search(r'xmlns\s*=\s*["\']%s["\']' % re.escape(uri), text):
        found.append("")
    return found


def strip_fields(text: str, fields: list[Field]) -> tuple[str, int]:
    """Removes each strippable field: a namespaced element, or a prefixed attribute."""
    removed = 0
    for f in fields:
        if not f.strip:
            continue
        if f.attr is None:
            for prefix in _prefixes(text, f.ns):
                tag = re.escape(f"{prefix}:{f.element}" if prefix else f.element)
                text, n = re.subn(r"<%s(?:\s[^>]*)?(?:/>|>.*?</%s\s*>)" % (tag, tag), "", text, flags=re.S)
                removed += n
        else:
            for prefix in filter(None, _prefixes(text, f.attr_ns)):
                attr = re.escape(f"{prefix}:{f.attr}")
                text, n = re.subn(r"""\s%s\s*=\s*(?:"[^"]*"|'[^']*')""" % attr, "", text)
                removed += n
    return text, removed


def strip_package(data: bytes, what: str) -> tuple[bytes, int]:
    """The package with its fields removed, inside embedded packages too, and how many."""
    with zipfile.ZipFile(io.BytesIO(data)) as zin:
        core = _core_part(zin) if what == "ooxml" else None
        changed, removed = {}, 0
        for name in zin.namelist():
            inner = kind(name)
            if inner in ("ooxml", "odf"):
                body, n = strip_package(zin.read(name), inner)
            elif (fields := [f for f in _fields(what, name, core) if f.strip]) and xml_findings(zin.read(name), name, fields):
                # Only a part that holds a name is rewritten; an empty field is left as it is.
                text, n = strip_fields(zin.read(name).decode("utf-8"), fields)
                body = text.encode("utf-8")
            else:
                continue
            if n:
                changed[name], removed = body, removed + n
        if not removed:
            return data, 0
        out = io.BytesIO()
        with zipfile.ZipFile(out, "w") as zout:
            for info in zin.infolist():
                body = changed[info.filename] if info.filename in changed else zin.read(info)
                zout.writestr(info, body, compress_type=info.compress_type)
    return out.getvalue(), removed


def strip_xmp(packet: bytes) -> tuple[bytes, int]:
    text, n = strip_fields(packet.decode("utf-8"), FIELDS["pdf"])
    return text.encode("utf-8"), n


def _replace(path: Path, write) -> None:
    """Writes the new file beside the old one, then swaps it in; a failure leaves the old."""
    tmp = path.with_name(path.name + ".strip-tmp")
    try:
        with open(tmp, "wb") as f:
            write(f)
        tmp.replace(path)
    finally:
        tmp.unlink(missing_ok=True)


def strip_pdf(path: Path) -> int:
    from pypdf import PdfReader, PdfWriter  # only stripping needs the venv

    if not pdf_findings(str(path)):
        return 0
    reader = PdfReader(path)
    if reader.is_encrypted:
        raise SystemExit(f"{path}: encrypted, not stripped")
    writer = PdfWriter(clone_from=reader)
    writer.pdf_header = reader.pdf_header
    removed = 0
    info = writer.metadata
    if info is not None and "/Author" in info:
        kept = {k: v for k, v in info.items() if k != "/Author"}
        writer.metadata = None
        if kept:
            writer.add_metadata(kept)
        removed += 1
    # pypdf's own `xmp_metadata.dc_creator = None` left the element in place in two of the
    # course PDFs, so the XMP packet is edited as XML, by namespace.
    meta = writer.root_object.get("/Metadata")
    if meta is not None:
        stream = meta.get_object()
        packet, n = strip_xmp(stream.get_data())
        if n:
            stream.set_data(packet)
            removed += n
    # Rewritten even when only an earlier revision held a name: the clone drops it.
    _replace(path, writer.write)
    return removed


def strip(path: Path) -> int:
    what = kind(path.name)
    if what == "pdf":
        return strip_pdf(path)
    if what not in ("ooxml", "odf"):
        raise SystemExit(f"{path}: not an Office, OpenDocument or PDF file this can strip")
    data, removed = strip_package(path.read_bytes(), what)
    if removed:
        _replace(path, lambda f: f.write(data))
    return removed


# Known answers: the readers and the stripper run on files built here, whose metadata is
# known, so a reader that misses a field (or reports everything) fails here first.

CT = '<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"/>'


def _rels(core: str) -> str:
    return ('<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">'
            f'<Relationship Id="r1" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="{core}"/>'
            '</Relationships>')


def _zip(members: dict) -> bytes:
    out = io.BytesIO()
    with zipfile.ZipFile(out, "w", zipfile.ZIP_DEFLATED) as z:
        for name, body in members.items():
            z.writestr(name, body, compress_type=zipfile.ZIP_STORED if name == "mimetype" else zipfile.ZIP_DEFLATED)
    return out.getvalue()


def _office(core: str | None, extra: dict | None = None, core_at: str = "docProps/core.xml") -> bytes:
    members = {"[Content_Types].xml": CT, "_rels/.rels": _rels("/" + core_at),
               "word/document.xml": '<?xml version="1.0"?><w:document xmlns:w="urn:w"/>'}
    if core is not None:
        members[core_at] = core
    return _zip(members | (extra or {}))


def _core(prefix: str, body: str) -> str:
    return (f'<?xml version="1.0" encoding="UTF-8" standalone="yes"?><cp:coreProperties xmlns:cp="{CP}" '
            f'xmlns:{prefix}="{DC}" xmlns:dcterms="http://purl.org/dc/terms/">{body}</cp:coreProperties>')


def _odf(meta: str, content: str = "<office:document-content/>") -> bytes:
    ns = f'xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:dc="{DC}" xmlns:meta="{META}"'
    return _zip({"mimetype": "application/vnd.oasis.opendocument.text",
                 "meta.xml": f'<?xml version="1.0"?><office:document-meta {ns}><office:meta>{meta}</office:meta></office:document-meta>',
                 "content.xml": content.replace("<office:document-content", f"<office:document-content {ns}", 1)})


# Shaped as LibreOffice 25 writes a revision and a comment into a .docx.
WORD_AUTHORS = {
    "word/comments.xml": f'<w:comments xmlns:w="{W}"><w:comment w:id="0" w:author="Cy Example" w:date="2026-01-01T00:00:00Z" w:initials=""/></w:comments>',
}


def _pdf(dirpath: str, info: str, xmp: str, extra: list[bytes] = ()) -> str:
    """A one-page PDF whose Info dictionary and XMP packet hold what is given, plus any extra
    unreferenced objects."""
    objs = [
        b"<< /Type /Catalog /Pages 2 0 R" + (b" /Metadata 4 0 R" if xmp else b"") + b" >>",
        b"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
        b"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 72 72] >>",
        f"<< /Type /Metadata /Subtype /XML /Length {len(xmp.encode()) + 1} >>\nstream\n{xmp}\nendstream".encode(),
        f"<< {info} >>".encode(),
        *extra,
    ]
    out = b"%PDF-1.4\n"
    offsets = []
    for i, o in enumerate(objs, 1):
        offsets.append(len(out))
        out += f"{i} 0 obj\n".encode() + o + b"\nendobj\n"
    xref = len(out)
    out += f"xref\n0 {len(objs) + 1}\n0000000000 65535 f \n".encode()
    out += b"".join(f"{off:010d} 00000 n \n".encode() for off in offsets)
    out += f"trailer\n<< /Size {len(objs) + 1} /Root 1 0 R /Info 5 0 R >>\nstartxref\n{xref}\n%%EOF\n".encode()
    path = os.path.join(dirpath, "f.pdf")
    with open(path, "wb") as f:
        f.write(out)
    return path


def _xmp(desc: str) -> str:
    return ('<?xpacket begin="" id="W5M0MpCehiHzreSzNTczkc9d"?><x:xmpmeta xmlns:x="adobe:ns:meta/">'
            f'<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">{desc}</rdf:RDF></x:xmpmeta><?xpacket end="w"?>')


def _expect(label: str, data: bytes, what: str, want: list[str], left: list[str] | None = None) -> None:
    """The package's findings are `want`; after stripping, `left` (none by default) remain,
    and every member that held no field is unchanged."""
    got = package_findings(data, what)
    assert got == want, f"{label}: {got} != {want}"
    assert "Example" not in " ".join(got) and "Ann" not in " ".join(got), f"{label}: a finding printed the value"
    stripped, _ = strip_package(data, what)
    assert package_findings(stripped, what) == (left or []), f"{label}: {package_findings(stripped, what)} left after stripping"
    with zipfile.ZipFile(io.BytesIO(data)) as a, zipfile.ZipFile(io.BytesIO(stripped)) as b:
        assert a.namelist() == b.namelist(), f"{label}: the members changed"
        for info in a.infolist():
            if not any(g.startswith(info.filename + " ") for g in got):
                assert a.read(info) == b.read(info.filename), f"{label}: {info.filename} changed"
            assert info.compress_type == b.getinfo(info.filename).compress_type, f"{label}: compression changed"


@contextlib.contextmanager
def _isolated_git():
    """Runs the block's git, check()'s included, on the repository each command names and
    no other: without every inherited GIT_ variable (rebase --exec and hooks export GIT_DIR,
    and git init then reinitialises the repository it names, #270), and without the
    user's and the system's config. Only the selftest uses it: --check, as a pre-commit
    hook, must read the index git hands it."""
    saved = dict(os.environ)
    for k in [k for k in os.environ if k.startswith("GIT_")]:
        del os.environ[k]
    os.environ.update(GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM="1")
    try:
        yield
    finally:
        os.environ.clear()
        os.environ.update(saved)


def _tree(root: str, names: tuple[str, ...]) -> dict[str, tuple]:
    """Every path under root/name, each name in names, with its type, mode and bytes."""
    out = {}
    for name in names:
        for dirpath, dirs, files in os.walk(os.path.join(root, name)):
            for n in dirs + files:
                p = os.path.join(dirpath, n)
                st = os.lstat(p)
                if os.path.islink(p):
                    out[p] = ("link", os.readlink(p))
                elif os.path.isdir(p):
                    out[p] = ("dir", st.st_mode)
                else:
                    with open(p, "rb") as f:
                        out[p] = ("file", st.st_mode, f.read())
    return out


def _selftest_staged(d: str, both: str) -> None:
    """--check --staged reads the staged blob: a clean working copy over a staged name
    still fails, as do a staged file that cannot be read and a type with no reader."""
    repo = os.path.join(d, "repo")
    subprocess.run(["git", "init", "-q", repo], check=True)

    def stage(name: str, data: bytes) -> None:
        with open(os.path.join(repo, name), "wb") as f:
            f.write(data)
        subprocess.run(["git", "-C", repo, "add", name], check=True)

    stage("a.docx", _office(both))
    with open(os.path.join(repo, "a.docx"), "wb") as f:
        f.write(strip_package(_office(both), "ooxml")[0])
    with contextlib.redirect_stderr(io.StringIO()) as err:
        assert check(True, repo) == 1, "check --staged passed a staged name"
    assert "holds 11 characters" in err.getvalue() and "Ann" not in err.getvalue(), "check printed the wrong thing"
    stage("a.docx", strip_package(_office(both), "ooxml")[0])
    assert check(True, repo) == 0, "check --staged failed a clean file"
    for name, data in [("b.pdf", b"not a pdf"), ("c.doc", b"\xd0\xcf\x11\xe0")]:
        stage(name, data)
        with contextlib.redirect_stderr(io.StringIO()):
            assert check(True, repo) == 1, f"check --staged passed {name}"
        subprocess.run(["git", "-C", repo, "rm", "-q", "--cached", name], check=True)


def selftest() -> None:
    both = _core("dc", "<dc:title>T</dc:title><dc:creator>Ann Example</dc:creator><cp:lastModifiedBy>Bo</cp:lastModifiedBy>")
    core = "docProps/core.xml"
    _expect("both fields", _office(both), "ooxml",
            [f"{core} dc:creator holds 11 characters", f"{core} cp:lastModifiedBy holds 2 characters"])
    assert b"<dc:title>T</dc:title>" in zipfile.ZipFile(io.BytesIO(strip_package(_office(both), "ooxml")[0])).read(core), "the title went too"
    _expect("another prefix", _office(_core("d", "<d:creator>Ann</d:creator>")), "ooxml", [f"{core} dc:creator holds 3 characters"])
    _expect("non-ASCII in characters", _office(_core("dc", "<dc:creator>Mapúa</dc:creator>")), "ooxml", [f"{core} dc:creator holds 5 characters"])
    _expect("empty and blank", _office(_core("dc", "<dc:creator></dc:creator><cp:lastModifiedBy>  </cp:lastModifiedBy><dc:creator/>")), "ooxml", [])
    _expect("another namespace", _office(_core("dc", '<o:creator xmlns:o="urn:other">X</o:creator>')), "ooxml", [])
    _expect("core found through the relationships", _office(_core("dc", "<dc:creator>Ann</dc:creator>"), core_at="props/c.xml"), "ooxml",
            ["props/c.xml dc:creator holds 3 characters"])
    _expect("a core.xml no relationship names", _office(None, {core: _core("dc", "<dc:creator>Ann</dc:creator>")}, core_at="props/c.xml"), "ooxml", [])
    _expect("no core properties", _office(None), "ooxml", [])
    _expect("the manager", _office(None, {"docProps/app.xml": f'<Properties xmlns="{EP}"><Manager>Ann</Manager><Company>Org</Company></Properties>'}),
            "ooxml", ["docProps/app.xml Manager holds 3 characters"])
    word = ["word/comments.xml w:author holds 10 characters"]
    _expect("a comment's author, left to clear by hand", _office(None, WORD_AUTHORS), "ooxml", word, left=word)
    inner = _office(_core("dc", "<dc:creator>Ann</dc:creator>"))
    _expect("an embedded workbook", _office(None, {"ppt/embeddings/Microsoft_Excel_Worksheet1.xlsx": inner}), "ooxml",
            ["ppt/embeddings/Microsoft_Excel_Worksheet1.xlsx > docProps/core.xml dc:creator holds 3 characters"])
    _expect("PowerPoint comment authors", _office(None, {"ppt/commentAuthors.xml": '<p:cmAuthorLst xmlns:p="urn:p"><p:cmAuthor id="0" name="Ann" initials="A"/></p:cmAuthorLst>'}),
            "ooxml", ["ppt/commentAuthors.xml comment author name holds 3 characters", "ppt/commentAuthors.xml comment author initials holds 1 characters"],
            left=["ppt/commentAuthors.xml comment author name holds 3 characters", "ppt/commentAuthors.xml comment author initials holds 1 characters"])
    _expect("Excel comment authors", _office(None, {"xl/comments1.xml": '<comments xmlns="urn:s"><authors><author>Ann</author></authors></comments>'}),
            "ooxml", ["xl/comments1.xml comment author holds 3 characters"], left=["xl/comments1.xml comment author holds 3 characters"])

    odf_meta = "<meta:initial-creator>Ann</meta:initial-creator><dc:creator>Ann</dc:creator><meta:printed-by>Bo</meta:printed-by><dc:title>T</dc:title>"
    _expect("OpenDocument meta.xml", _odf(odf_meta), "odf",
            ["meta.xml meta:initial-creator holds 3 characters", "meta.xml dc:creator holds 3 characters", "meta.xml meta:printed-by holds 2 characters"])
    stripped = strip_package(_odf(odf_meta), "odf")[0]
    with zipfile.ZipFile(io.BytesIO(stripped)) as z:
        first = z.infolist()[0]
        assert first.filename == "mimetype" and first.compress_type == zipfile.ZIP_STORED, "the mimetype is no longer first and stored"
        assert b"<dc:title>T</dc:title>" in z.read("meta.xml"), "the OpenDocument title went too"
    annotation = '<office:document-content><office:annotation><dc:creator>Cy</dc:creator></office:annotation></office:document-content>'
    left = ["content.xml annotation or change dc:creator holds 2 characters"]
    _expect("an OpenDocument annotation, left to clear by hand", _odf("", annotation), "odf", left, left=left)

    for label, data in [("not a zip", b"not a zip"), ("no relationships", _zip({"docProps/core.xml": both})),
                        ("truncated core.xml", _office(f'<cp:coreProperties xmlns:cp="{CP}"><cp:lastModifiedBy>Bo'))]:
        try:
            package_findings(data, "ooxml")
        except (zipfile.BadZipFile, ET.ParseError):
            continue
        raise AssertionError(f"office {label}: read as clean")

    dc_xmp = _xmp(f'<rdf:Description rdf:about="" xmlns:dc="{DC}"><dc:creator><rdf:Seq><rdf:li>Ann Example</rdf:li></rdf:Seq></dc:creator></rdf:Description>')
    raw = ["an /Author string in the file's bytes holds 11 bytes"]
    pdfs = [
        ("author and XMP creator", "/Title (T) /Author (Ann Example)", dc_xmp, [],
         ["/Author holds 11 characters", "XMP dc:creator holds 11 characters"] + raw),
        ("XMP creator as an attribute, another prefix", "/Title (T)",
         _xmp(f'<rdf:Description rdf:about="" xmlns:d="{DC}" d:creator="Ann"/>'), [], ["XMP dc:creator holds 3 characters"]),
        ("clean, with empty and byte-order-mark-only authors", "/Title (T) /Author ()",
         _xmp(f'<rdf:Description rdf:about="" xmlns:dc="{DC}"><dc:creator><rdf:Seq/></dc:creator></rdf:Description>'),
         [b"<< /Author <FEFF> >>", b"<< /Author (\\376\\377) >>"], []),
        ("no XMP", "/Title (T)", "", [], []),
        ("an /Author only an earlier revision holds", "/Title (T)", "", [b"<< /Author (Ann Example) >>"], raw),
        ("an /Author inside a compressed object stream", "/Title (T)", "",
         [b"<< /Filter /FlateDecode /Length 0 >>\nstream\n" + zlib.compress(b"<< /Author <FEFF0041006E006E> >>") + b"\nendstream"],
         ["an /Author string in the file's bytes holds 3 bytes"]),
    ]
    with tempfile.TemporaryDirectory() as d:
        for label, info, xmp, extra, want in pdfs:
            got = pdf_findings(_pdf(d, info, xmp, extra))
            assert got == want, f"pdf {label}: {got} != {want}"
            packet, _ = strip_xmp(xmp.encode())
            assert all("XMP" not in f for f in pdf_findings(_pdf(d, info, packet.decode(), extra))), f"pdf {label}: XMP creator survived stripping"

        path = os.path.join(d, "broken.pdf")
        with open(path, "wb") as f:
            f.write(b"not a pdf")
        try:
            pdf_findings(path)
        except subprocess.CalledProcessError:
            pass
        else:
            raise AssertionError("pdf not a pdf: read as clean")

        # The staged checks build a throwaway repository. Run as git runs a command from
        # rebase --exec or a hook, with GIT_DIR naming a linked worktree's git directory
        # (#270), they must leave that repository byte for byte as it was: an inherited
        # GIT_DIR once turned their git init into core.bare=true in the main checkout.
        outer = os.path.join(d, "outer")
        with _isolated_git():
            for args in (["init", "-q", "-b", "main", outer],
                         ["-C", outer, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "--allow-empty", "-m", "outer"],
                         ["-C", outer, "worktree", "add", "-q", os.path.join(d, "outer-wt")]):
                subprocess.run(["git", *args], check=True)
        before = _tree(d, ("outer", "outer-wt"))
        assert os.path.join(outer, ".git", "config") in before, "the snapshot cannot see the config a stray git init rewrites"
        saved = dict(os.environ)
        os.environ["GIT_DIR"] = os.path.join(outer, ".git", "worktrees", "outer-wt")
        os.environ["GIT_INDEX_FILE"] = os.path.join(os.environ["GIT_DIR"], "index")
        try:
            with _isolated_git():
                _selftest_staged(d, both)
        finally:
            os.environ.clear()
            os.environ.update(saved)
        assert _tree(d, ("outer", "outer-wt")) == before, "the staged checks changed the repository an inherited GIT_DIR named"
    print("selftest ok")


def main(argv: list[str]) -> int:
    if argv == ["--selftest"]:
        selftest()
        return 0
    if argv[:1] == ["--check"] and argv[1:] in ([], ["--staged"]):
        return check(staged=argv[1:] == ["--staged"])
    if not argv or argv[0].startswith("-"):
        print(__doc__.split("\n\n")[1], file=sys.stderr)
        return 2
    status = 0
    for arg in argv:
        path = Path(arg)
        n = strip(path)
        left = findings(str(path), kind(path.name))
        print(f"{path}: {n} field(s) removed" + (f", {len(left)} left to clear by hand" if left else ""))
        for f in left:
            print(f"  {f}", file=sys.stderr)
        status = status or (1 if left else 0)
    return status


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
