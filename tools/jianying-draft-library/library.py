"""Portable Jianying project archive. The editor is only ever pointed at a local copy."""
import contextlib
import hashlib
import json
import os
from pathlib import Path, PureWindowsPath
import re
import shutil
import subprocess
import sys
import time
import unicodedata
import uuid

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "jianying-draft-split"))
from draft import CONTENT, DraftError, chapter_number, CHAPTER_MARK, LEADING_NUMBER, read_document, run

LIB = "剪映草稿库"
SCHEMA = 1
ASSET = "@@huahua/asset/"
INNER = "@@huahua/draft/"
BUILTIN = "@@huahua/editor/"
CACHE = "@@huahua/cache/"
CONTROL = ("draft_meta_info.json", *CONTENT)
PRESERVED_CONFIG = "draft_biz_config.json"
PRESERVED_CONFIG_WARNING = f"{PRESERVED_CONFIG}：剪映附属设置按原文件保留，跨版本效果需核对。"
NO_COPY = {".backup", ".recycle_bin", "crypto_key_store.dat", "crypto_key_store.dat.bak",
           "template.tmp", "template-2.tmp", "qr_upload", "root_meta_info.json"}
PATH_KEYS = {"path", "media_path", "file_path", "resource_path", "font_path", "audio_path",
             "video_path", "image_path", "static_cover_image_path", "draft_cover",
             "cover_path", "local_path", "material_path", "draft_json_file"}
LOCATION_KEYS = {"draft_fold_path", "draft_root_path"}
MEDIA_SUFFIX = {".mp4", ".mov", ".mkv", ".wav", ".mp3", ".flac", ".m4a", ".png", ".jpg",
                ".jpeg", ".webp", ".gif", ".srt", ".ttf", ".otf", ".aac", ".webm"}
HEX = re.compile(r"^[a-f0-9]{64}$")
ASSET_NAME = re.compile(r"^[a-f0-9]{64}(?:\.[a-z0-9]{1,12})?$")
REPARSE = 0x400
BLOCK = 1024 * 1024


def output(value):
    print(json.dumps(value, ensure_ascii=False, separators=(",", ":")), flush=True)


def check(cancel):
    if cancel and cancel.exists():
        raise InterruptedError("已暂停；重试原任务会复用已校验的文件。")


def read(path):
    with path.open(encoding="utf-8-sig") as f:
        return json.load(f)


def jbytes(value):
    return json.dumps(value, ensure_ascii=False, separators=(",", ":")).encode("utf-8")


def atomic(path, data):
    tmp = path.with_name("." + path.name + "." + uuid.uuid4().hex + ".tmp")
    try:
        with tmp.open("xb") as f:
            f.write(data)
            f.flush()
            os.fsync(f.fileno())
        os.replace(tmp, path)
    finally:
        tmp.unlink(missing_ok=True)


def lock(path, cancel=None):
    """Byte-range locks are released by Windows on process death, including over SMB."""
    @contextlib.contextmanager
    def acquire():
        import msvcrt
        with path.open("a+b") as f:
            f.seek(0)
            deadline = time.monotonic() + 30
            while True:
                check(cancel)
                try:
                    msvcrt.locking(f.fileno(), msvcrt.LK_NBLCK, 1)
                    break
                except OSError:
                    if time.monotonic() >= deadline:
                        raise DraftError("另一个操作正在使用此草稿库，请稍后重试。")
                    time.sleep(.2)
            try:
                yield
            finally:
                f.seek(0)
                msvcrt.locking(f.fileno(), msvcrt.LK_UNLCK, 1)
    return acquire()


def reparse(path):
    return bool(getattr(path.lstat(), "st_file_attributes", 0) & REPARSE) or path.is_symlink()


def contains(parent, child):
    return child == parent or parent in child.parents


def safe_join(root, rel):
    p = PureWindowsPath(rel)
    if not p.parts or p.is_absolute() or p.drive or p.root or any(
            x in {".", ".."} or ":" in x or x.endswith((".", " ")) for x in p.parts):
        raise DraftError("草稿库记录包含无效文件路径。")
    path = root
    for segment in p.parts:
        path = path / segment
        if (path.exists() or path.is_symlink()) and reparse(path):
            raise DraftError(f"草稿库不能通过链接读取或写入：{segment}")
    return path


def clean_name(value, label="名称"):
    if not isinstance(value, str):
        raise DraftError(f"请输入{label}。")
    value = unicodedata.normalize("NFC", value.strip())
    if not value or len(value.encode("utf-16-le")) > 160:
        raise DraftError(f"{label}必须为 1–80 个字符。")
    if re.search(r'[<>:"/\\|?*\x00-\x1f]', value) or value.endswith(".") or PureWindowsPath(value).is_reserved() or value in {".", ".."}:
        raise DraftError(f"{label}含 Windows 不允许的字符或保留名称：{value}")
    return value


def ep_key(value):
    text = unicodedata.normalize("NFKC", value).strip()
    m = re.fullmatch(r"(?:第\s*)?([0-9]+|[零〇一二两三四五六七八九十百千]+)(?:\s*[集章])?(?:\s*[-–—]\s*([0-9]+)(?:[集章])?|\s*([上下前后])半?(?:部分|段)?)?", text)
    if not m:
        raise DraftError(f"集号格式不正确：{value}。可填 1、1-2 或 1下半部分。")
    number = chapter_number(m[1])
    sub = str(int(m[2])) if m[2] else {"上": "上半部分", "前": "上半部分", "下": "下半部分", "后": "下半部分"}.get(m[3], "")
    if not 1 <= number <= 99999 or (m[2] and not 1 <= int(m[2]) <= 99999):
        raise DraftError("集号或续段编号超出范围。")
    return str(number) + (("-" if m[2] else "") + sub if sub else "")


def infer(name):
    value = unicodedata.normalize("NFKC", name)
    value = re.sub(r"(第\s*[0-9零〇一二两三四五六七八九十百千]+)章", r"\1集", value)
    m = CHAPTER_MARK.search(value) or LEADING_NUMBER.search(value)
    if not m:
        return ""
    tail = value[m.end():]
    half = re.match(r"^[\s_\-()]*([上下前后])半?(?:部分|段)?", tail)
    if half:
        return ep_key(m[1] + half[1])
    suffix = re.match(r"^[-_](\d{1,5})(?!\d)(?=$|[\s_(])", tail)
    return ep_key(m[1] + ("-" + (m[2] or suffix[1]) if m[2] or suffix else ""))


def display_episode(value):
    match = re.match(r"^(\d+)(.*)$", value)
    return f"第{match[1]}集{match[2]}"


def lookup_drafts(source):
    source = source.resolve(strict=True)
    if not source.is_dir():
        raise DraftError("请选择剪映草稿文件夹。")
    has_content = lambda d: any((d / n).is_file() for n in CONTENT)
    folders = [source] if has_content(source) else [p for p in source.iterdir()
        if p.is_dir() and not p.name.startswith(".") and not reparse(p) and has_content(p)]
    result = []
    catalog = {}
    catalog_dir = source.parent if has_content(source) else source
    if (catalog_dir / "root_meta_info.json").is_file():
        with contextlib.suppress(ValueError, OSError, KeyError):
            catalog = {str(Path(x.get("draft_fold_path", "")).name).casefold(): x
                       for x in read(catalog_dir / "root_meta_info.json")["all_draft_store"]}
    for folder in folders:
        record = dict(catalog.get(folder.name.casefold(), {}))
        with contextlib.suppress(ValueError, OSError):
            metadata = read(folder / "draft_meta_info.json")
            if isinstance(metadata, dict):
                record.update(metadata)
        name = record.get("draft_name") or folder.name
        edited = record.get("tm_draft_modified")
        modified = edited / 1_000_000 if type(edited) in (int, float) and 0 < edited < 253402300000000000 else None
        if modified is None:
            modified = max((folder / n).stat().st_mtime for n in CONTENT if (folder / n).is_file())
        result.append(dict(path=str(folder), name=name, episode=infer(name), duration=record.get("tm_duration") or 0,
                           modified=modified))
    return sorted(result, key=lambda item: (-item["modified"], item["name"]))


def file_info(path, cancel):
    h = hashlib.sha256()
    before = path.stat()
    with path.open("rb") as f:
        for block in iter(lambda: f.read(BLOCK), b""):
            check(cancel)
            h.update(block)
    after = path.stat()
    if (before.st_size, before.st_mtime_ns) != (after.st_size, after.st_mtime_ns):
        raise DraftError(f"文件正在变化，请保存草稿后重试：{path.name}")
    return h.hexdigest(), before.st_size, before.st_mtime_ns


def verify(path, info, cancel):
    if not path.is_file() or file_info(path, cancel)[:2] != tuple(info[:2]):
        raise DraftError(f"文件缺失或校验失败：{path.name}")


def present(path, info):
    return path.is_file() and path.stat().st_size == info[1]


def copy_verified(src, dst, info, cancel):
    if dst.is_file():
        verify(dst, info, cancel)
        return False
    dst.parent.mkdir(parents=True, exist_ok=True)
    part = dst.with_name("." + dst.name + ".part")
    if part.exists() and reparse(part):
        raise DraftError("临时文件指向其他位置，请检查草稿库目录。")
    # Resume from completed blocks only after comparing the bytes already written.
    with src.open("rb") as fi, part.open("a+b") as fo:
        fo.seek(0)
        size = 0
        while True:
            check(cancel)
            existing = fo.read(BLOCK)
            if not existing:
                break
            if fi.read(len(existing)) != existing:
                fo.seek(0)
                fo.truncate()
                fi.seek(0)
                size = 0
                break
            size += len(existing)
        if size > info[1]:
            fo.seek(0)
            fo.truncate()
            fi.seek(0)
        for chunk in iter(lambda: fi.read(BLOCK), b""):
            check(cancel)
            fo.write(chunk)
        fo.flush()
        os.fsync(fo.fileno())
    verify(part, info, cancel)
    os.replace(part, dst)
    return True


def paths_in(root):
    for directory, dirs, files in os.walk(root, onerror=lambda exc: (_ for _ in ()).throw(exc)):
        d = Path(directory)
        dirs[:] = [name for name in dirs if name.casefold() not in NO_COPY and not name.startswith(".huahua-")]
        for name in dirs:
            if reparse(d / name):
                raise DraftError(f"草稿含目录链接，无法安全归集：{name}")
        for name in files:
            low = name.casefold()
            if low in NO_COPY or low.endswith((".tmp", ".bak", ".backup", ".lock")):
                continue
            path = d / name
            if reparse(path):
                raise DraftError(f"草稿含文件链接，无法安全归集：{name}")
            yield path.relative_to(root).as_posix(), path


def codec_for(request):
    exe, editor = request.get("codec"), request.get("editor")
    if exe and editor and Path(exe).is_file() and (Path(editor) / "videoeditor.dll").is_file():
        return exe, editor
    return None


def is_document(rel):
    path = PureWindowsPath(rel)
    return path.suffix.casefold() == ".json" and (path.name in CONTROL or
        path.name in {"draft_virtual_store.json", "draft_agency_config.json", "draft_biz_config.json",
                      "attachment_editing.json", "attachment_pc_common.json", "key_value.json"}
        or bool({x.casefold() for x in path.parts[:-1]} & {"timelines", "subdraft", "common_attachment", "resources"}))


def read_documents(files, codec):
    docs, warnings = {}, []
    for rel, path in files.items():
        if not is_document(rel):
            continue
        try:
            docs[rel] = (read(path), False)
        except (ValueError, UnicodeError):
            try:
                docs[rel] = read_document(path, codec)
            except (DraftError, OSError, ValueError, subprocess.SubprocessError):
                if PureWindowsPath(rel).name in CONTROL or "timelines" in rel.casefold() or "subdraft" in rel.casefold():
                    raise
                warnings.append(f"{rel}：剪映附属设置按原文件保留，跨版本效果需核对。")
    return docs, warnings


def normalize(source, files, docs, cancel, mapping=None):
    assets, warnings, trees = {}, set(), {}
    missing = set()
    meta = docs.get("draft_meta_info.json", ({}, False))[0]
    old_base = str(meta.get("draft_fold_path", "")).replace("\\", "/").rstrip("/")
    stamps = {}
    inner_paths = {rel.casefold(): rel for rel in files}
    cache = {}

    # IDs mentioned by timelines, compound drafts and other material entries
    # must keep their media. An entry with an unreferenced ID in the video or
    # audio bin may keep its metadata even if the old source path is gone.
    references = set()
    def gather_references(value, key=""):
        if isinstance(value, dict):
            for name, child in value.items():
                if name.casefold() != "id":
                    gather_references(child, name.casefold())
        elif isinstance(value, list):
            for child in value:
                gather_references(child, key)
        elif isinstance(value, str) and value:
            references.add(value)
    for rel, (document, _) in docs.items():
        if PureWindowsPath(rel).name != "draft_meta_info.json":
            gather_references(document)

    def visit(value, key="", where="", chain=(), can_skip=False, has_timeline=False):
        check(cancel)
        if isinstance(value, dict):
            if "materials" in value:
                has_timeline = isinstance(value.get("tracks"), list)
            material = value.get("id")
            is_bin = len(chain) >= 3 and chain[-3:] in (("materials","videos","[]"), ("materials","audios","[]"))
            if is_bin:
                can_skip = has_timeline and isinstance(material, str) and bool(material) and material not in references
            return {k: visit(v, k.casefold(), where, chain + (k.casefold(),), can_skip, has_timeline) for k, v in value.items()}
        if isinstance(value, list):
            return [visit(v, key, where, chain + ("[]",), can_skip, has_timeline) for v in value]
        if not isinstance(value, str) or not value:
            return value
        text = value.replace("\\", "/")
        if key in LOCATION_KEYS:
            return ""
        token = re.match(r"^##_draftpath_placeholder[^#]*_##(?:/|$)", text)
        absolute = bool(PureWindowsPath(text).is_absolute())
        if text.startswith("file://") and key in PATH_KEYS:
            from urllib.parse import urlparse, unquote
            url = urlparse(text)
            return visit(("//" + url.netloc + unquote(url.path)) if url.netloc else unquote(url.path).lstrip("/"), key, where, chain, can_skip, has_timeline)
        if text.startswith(("https://", "http://")) and key in PATH_KEYS:
            warnings.add(f"{where}：包含联网或特殊素材引用（{key}）")
            return value
        if not (token or (absolute and key != "content") or key in PATH_KEYS):
            return value
        if key in {"draft_cover", "static_cover_image_path"} and text in {"none", "null"}:
            return ""
        if text.startswith("##_") and not token:
            warnings.add(f"{where}：含剪映专用资源引用（{key}）")
            return value
        rel = None
        if token:
            rel = text[token.end():]
        elif old_base and text.casefold().startswith(old_base.casefold() + "/"):
            rel = text[len(old_base) + 1:]
        elif absolute and contains(source, Path(text)):
            rel = Path(text).relative_to(source).as_posix()
        elif not absolute:
            local = (source / PureWindowsPath(where).parent / Path(text)).resolve()
            if contains(source, local) and local.is_file():
                rel = local.relative_to(source).as_posix()
            elif contains(source, (source / Path(text)).resolve()) and (source / Path(text)).is_file():
                rel = (source / Path(text)).resolve().relative_to(source).as_posix()
        if rel is not None and rel.casefold() in inner_paths:
            return INNER + inner_paths[rel.casefold()]
        if rel is not None:
            prefix = rel.rstrip("/") + "/"
            child = next((p for p in files if p.casefold().startswith(prefix.casefold())), None)
            if child:
                return INNER + child[:len(prefix) - 1]
        candidate = Path(text) if absolute else None
        if candidate is not None and not candidate.exists() and mapping:
            former, replacement = mapping
            if contains(former, candidate):
                corrected = safe_join(replacement, candidate.relative_to(former).as_posix())
                if corrected.exists():
                    candidate = corrected
        share = re.match(r"^//192\.168\.110\.(220|221)/(短剧项目/.+)$", text)
        if share and candidate is not None and not candidate.exists():
            alternate = Path(f"//192.168.110.{441-int(share[1])}/{share[2]}")
            if alternate.exists():
                candidate = alternate
        builtin = re.search(r"/(?:Jianying_Pro|Apps)/[\d.]+/(Resources/(?:Default[^/]+|Font/SystemFont|audiosami)/.+)$", text, re.I)
        if builtin:
            return BUILTIN + builtin[1]
        if candidate is not None and candidate.is_file() and not reparse(candidate):
            ident = str(candidate.resolve()).casefold()
            if ident not in cache:
                info = file_info(candidate, cancel)
                ext = candidate.suffix.casefold()
                ext = ext if re.fullmatch(r"\.[a-z0-9]{1,12}", ext) else ""
                cache[ident] = info[0] + ext
                assets.setdefault(cache[ident], (candidate, info))
                stamps[candidate] = info
            return ASSET + cache[ident]
        if candidate is not None and candidate.is_dir() and not reparse(candidate):
            ident = str(candidate.resolve()).casefold()
            if ident not in trees:
                members = [(r, p, file_info(p, cancel)) for r, p in sorted(paths_in(candidate))]
                if not members:
                    raise DraftError(f"资源文件夹为空：{candidate.name}")
                stamp = hashlib.sha256(jbytes([(r, info[:2]) for r, _, info in members])).hexdigest()
                group = "归集资源/" + stamp
                trees[ident] = group, {group + "/" + r: (p, info) for r, p, info in members}
            return INNER + trees[ident][0]
        if key in {"draft_cover", "static_cover_image_path"}:
            return INNER + "draft_cover.jpg" if "draft_cover.jpg" in files else ""
        cache_match = re.search(r"/JianyingPro/User Data/Cache/(.+)$", text, re.I)
        if cache_match and (text.casefold().endswith(".beat") or cache_match[1].split("/")[0].casefold() in
                            {"effect", "artisteffect", "filter", "font", "sticker", "transition"}):
            warnings.add(f"{where}：原电脑缺少剪映缓存资源 {cache_match[1]}，打开后请核对效果。")
            return CACHE + cache_match[1]
        if token or absolute or key in {"file_path", "media_path"} or Path(text).suffix.casefold() in MEDIA_SUFFIX:
            doc_name = PureWindowsPath(where).name
            if (doc_name == "draft_meta_info.json" and key in {"file_path", "media_path", "path", "src_path"}
                    or doc_name == "draft_agency_config.json" and key == "source_path"
                    or can_skip and key == "path"):
                warnings.add(f"{where}：忽略不在时间线中的失效素材索引 {Path(text).name}。")
                return ""
            missing.add(f"{where}：{text}")
        elif text:
            warnings.add(f"{where}：含未归集的资源引用（{key}）")
        return value

    portable = {rel: (visit(doc, where=rel), encrypted) for rel, (doc, encrypted) in docs.items()}
    if missing:
        raise DraftError("缺少素材或资源：\n" + "\n".join(sorted(missing)[:15]))
    resources = {r: pair for _, group in trees.values() for r, pair in group.items()}
    return portable, assets, sorted(warnings), stamps, resources


def layout(path):
    path = path.resolve(strict=True)
    if path.name == LIB:
        return path
    return safe_join(path, LIB)


def series_key(drama, episode):
    return hashlib.sha256((unicodedata.normalize("NFKC", drama).casefold() + "\0" + episode).encode()).hexdigest()[:24]


def named_version(library, name, version):
    parent = safe_join(library, "剧集/" + clean_name(name))
    parent.mkdir(parents=True, exist_ok=True)
    label = f"V{version:03d}"
    target = safe_join(parent, label)
    suffix = 2
    while target.exists():
        target = safe_join(parent, f"{label} ({suffix})")
        suffix += 1
    return target


def asset_file(library, folder, record, asset):
    if not ASSET_NAME.fullmatch(asset):
        raise DraftError("共享素材标识无效。")
    if record.get("asset_location") == "version":
        return safe_join(folder, "素材/" + asset)
    return safe_join(library, "公共素材/" + asset[:2] + "/" + asset)


def version_rows(library, series=None):
    tree = safe_join(library, "剧集")
    if not tree.is_dir():
        return
    for entry in tree.iterdir():
        if not entry.is_dir() or reparse(entry):
            continue
        for version in entry.iterdir():
            legacy = re.fullmatch(r"[a-f0-9]{24}", entry.name) and re.fullmatch(r"[a-f0-9]{32}", version.name)
            if not (legacy or re.fullmatch(r"V[0-9]{3,}(?: \([0-9]+\))?", version.name)):
                continue
            if not version.is_dir() or reparse(version):
                continue
            manifest = safe_join(version, "记录.json")
            if not manifest.is_file():
                continue
            try:
                record = read(manifest)
                record_series, record_id = record.get("series", ""), record.get("id", "")
                if record.get("schema") != SCHEMA or not re.fullmatch(r"[a-f0-9]{32}", record_id):
                    continue
                if record_series != series_key(record["drama"], record["episode"]) or series and record_series != series:
                    continue
                if legacy and (record_id != version.name or record_series != entry.name):
                    continue
                yield version, record
            except (ValueError, OSError, TypeError, AttributeError, KeyError):
                continue


def upload_names(row, request):
    drama_override = (row.get("drama") or request.get("drama") or "").strip()
    number = (row.get("episode") or "").strip()
    episode = ep_key(number) if number or drama_override else ""
    if drama_override:
        drama = clean_name(drama_override, "剧名")
        default_name = f"{drama}-{display_episode(episode)}"
    else:
        original = row.get("originalName")
        if not original:
            project = Path(row["path"])
            original = next((item["name"] for item in lookup_drafts(project)), project.name)
        drama = clean_name(original, "原草稿名称")
        default_name = drama
    prefix = (request.get("prefix") or "").strip()
    if prefix:
        default_name = f"{prefix}-{default_name}"
    name = clean_name((row.get("name") or "").strip() or default_name)
    return episode, drama, name


def make_plan(row, request, cancel):
    src = Path(row["path"]).resolve(strict=True)
    episode, drama, name = upload_names(row, request)
    files = dict(paths_in(src))
    if not any(n in files for n in CONTENT) or "draft_meta_info.json" not in files:
        raise DraftError("草稿缺少工程或元数据文件。")
    stats = {r: file_info(p, cancel) for r, p in files.items()}
    docs, read_warnings = read_documents(files, codec_for(request))
    former, replacement = request.get("oldMedia", ""), request.get("newMedia", "")
    mapping = None
    if former or replacement:
        if not (PureWindowsPath(former).is_absolute() and replacement and Path(replacement).is_dir()):
            raise DraftError("请同时填写原素材绝对目录和可访问的新素材目录。")
        mapping = Path(former), Path(replacement).resolve(strict=True)
    portable, assets, warnings, external_stamps, resources = normalize(src, files, docs, cancel, mapping)
    for rel, (path, info) in resources.items():
        if rel in files:
            raise DraftError(f"草稿包含重名资源：{rel}")
        files[rel] = path
        stats[rel] = info
    warnings = sorted(set(warnings + read_warnings))
    signature = hashlib.sha256(jbytes([sorted((r, x[:2]) for r, x in stats.items()),
                                        sorted(assets), drama, episode])).hexdigest()
    duration = next((portable[n][0].get("duration", 0) for n in CONTENT if n in portable), 0)
    return src, drama, episode, name, files, portable, assets, warnings, stats, external_stamps, signature, duration


def upload(row, request, cancel):
    src, drama, episode, name, files, docs, assets, warnings, stats, ext_stats, sig, duration = make_plan(row, request, cancel)
    library = layout(Path(request["destination"]))
    if contains(src, library) or contains(library, src):
        raise DraftError("共享库与源草稿不能互相包含，请选择另一处输出位置。")
    library.mkdir(exist_ok=True)
    series = series_key(drama, episode)
    user = str(request["user"])
    author = str(request["author"])
    stage_root = safe_join(library, ".上传中")
    stage_root.mkdir(exist_ok=True)
    job = hashlib.sha256(jbytes([sig, user, name])).hexdigest()[:32]
    stage = safe_join(stage_root, job)
    with lock(safe_join(library, ".上传锁"), cancel):
        previous = list(version_rows(library, series))
        for version, record in previous:
            if record["fingerprint"] == sig and record["name"] == name and record["user"] == user:
                for rel, item in record["files"].items():
                    verify(safe_join(version, "草稿/" + rel), item, cancel)
                for asset, item in record["assets"].items():
                    verify(asset_file(library, version, record, asset), item, cancel)
                return uploaded("已存在", 0, record, library, src, files, stats, request, cancel, version)
        stage.mkdir(exist_ok=True)
        copied = 0
        file_index, asset_index = {}, {}
        for i, (asset, (path, info)) in enumerate(assets.items(), 1):
            output(dict(progress=f"{name}：校验素材 {i}/{len(assets)} · {path.name}"))
            target = safe_join(stage, "素材/" + asset)
            copied += info[1] if copy_verified(path, target, info, cancel) else 0
            asset_index[asset] = list(info[:2])
        for i, (rel, path) in enumerate(files.items(), 1):
            check(cancel)
            target = safe_join(stage, "草稿/" + rel)
            if rel in docs:
                data = jbytes(docs[rel][0])
                target.parent.mkdir(parents=True, exist_ok=True)
                atomic(target, data)
                file_index[rel] = [hashlib.sha256(data).hexdigest(), len(data)]
                verify(target, file_index[rel], cancel)
            else:
                copied += stats[rel][1] if copy_verified(path, target, stats[rel], cancel) else 0
                file_index[rel] = list(stats[rel][:2])
        if set(dict(paths_in(src))) != {r for r, p in files.items() if contains(src, p)}:
            raise DraftError("草稿文件清单在上传期间变化，请保存后重试。")
        for path, info in [(p, stats[r]) for r, p in files.items()] + list(ext_stats.items()):
            current = path.stat()
            if (current.st_size, current.st_mtime_ns) != tuple(info[1:]):
                raise DraftError(f"文件在上传期间变化，请保存后重试：{path.name}")
        check(cancel)
        record = dict(schema=SCHEMA, id=job, series=series, drama=drama, episode=episode, name=name,
                      user=user, author=author, created=time.time(), duration=duration, warnings=warnings,
                      files=file_index, assets=asset_index, asset_location="version", documents=list(docs), fingerprint=sig,
                      encrypted=[rel for rel, (_, enc) in docs.items() if enc],
                      version=max((m["version"] for _, m in previous), default=0) + 1)
        atomic(safe_join(stage, "记录.json"), jbytes(record))
        final = named_version(library, name, record["version"])
        if any(previous_record["id"] == job for _, previous_record in previous):
            # A renamed version still owns its previous deterministic identifier.
            record["id"] = uuid.uuid4().hex
            atomic(safe_join(stage, "记录.json"), jbytes(record))
        os.rename(stage, final)
        return uploaded("已上传", copied, record, library, src, files, stats, request, cancel, final)


class EditorOpen(DraftError):
    pass


def cleanup_blockers(record, local_files):
    blockers = []
    for warning in record["warnings"]:
        if warning == PRESERVED_CONFIG_WARNING:
            original = local_files.get(PRESERVED_CONFIG)
            archived = record["files"].get(PRESERVED_CONFIG)
            if original and archived and PRESERVED_CONFIG not in record["documents"] and list(original[:2]) == list(archived[:2]):
                continue
        blockers.append(warning)
    return blockers


def uploaded(state, copied, record, library, src, files, stats, request, cancel, folder):
    result = dict(name=record["name"], state=state, bytes=copied, warnings=record["warnings"],
                  source=str(src), archive=str(folder), removed=False)
    if not request.get("removeLocal"):
        return result
    try:
        local_files = {rel: stats[rel] for rel, path in files.items() if contains(src, path)}
        blockers = cleanup_blockers(record, local_files)
        if blockers:
            raise DraftError("共享草稿有待核对项目 · " + blockers[0])
        receipt = dict(source=str(src), selection=request["source"], name=record["name"], user=record["user"],
                       library=str(library), series=record["series"], id=record["id"], fingerprint=record["fingerprint"],
                       files=local_files)
        try:
            recovered = recycle_local(receipt, cancel)
            result.update(removed=True, cleanup=f"本地草稿已移入可恢复目录：{recovered}")
        except (EditorOpen, InterruptedError):
            if not request.get("cleanupQueue"):
                raise
            queue = Path(request["cleanupQueue"])
            queue.mkdir(parents=True, exist_ok=True)
            key = hashlib.sha256(jbytes(str(src).casefold())).hexdigest()
            # Old plugin builds treat every warning as a blocker and discard JSON receipts.
            suffix = ".verified" if record["warnings"] else ".json"
            atomic(safe_join(queue, key + suffix), jbytes(receipt))
            result.update(cleanupPending=True, cleanup="待清理，剪映退出后复核")
    except (InterruptedError, OSError, DraftError, ValueError, KeyError, TypeError, subprocess.SubprocessError) as error:
        result["cleanup"] = f"本地草稿保留：{error}"
    return result


def recycle_local(receipt, cancel):
    source_path = Path(receipt["source"]).absolute()
    src = source_path.resolve(strict=True)
    selected = Path(receipt["selection"]).resolve(strict=True)
    if src != selected and src.parent != selected:
        raise DraftError("草稿不在本次选择的位置")
    import ctypes
    if ctypes.windll.kernel32.GetDriveTypeW(str(src.anchor)) != 3 or any(reparse(p) for p in (source_path, *source_path.parents)):
        raise DraftError("仅可清理本机磁盘中的草稿")
    root = src.parent
    with lock(safe_join(root, ".huahua-草稿锁"), cancel):
        if editor_running():
            raise EditorOpen("剪映仍在运行")
        local_files = dict(paths_in(src))
        if set(local_files) != set(receipt["files"]):
            raise DraftError("草稿文件清单已变化")
        for rel, path in local_files.items():
            if file_info(path, cancel)[:2] != tuple(receipt["files"][rel][:2]):
                raise DraftError(f"草稿文件已变化：{rel}")
        index = safe_join(root, "root_meta_info.json")
        original = index.read_bytes() if index.is_file() else None
        index_update = None
        if original is not None:
            data = json.loads(original.decode("utf-8-sig"))
            rows = data.get("all_draft_store")
            if not isinstance(rows, list):
                raise DraftError("剪映列表格式不兼容")
            removed = [entry for entry in rows if entry.get("draft_fold_path") and
                       Path(entry["draft_fold_path"]).resolve() == src]
            if removed:
                data["all_draft_store"] = [entry for entry in rows if entry not in removed]
                ids = data.get("draft_ids")
                if isinstance(ids, list):
                    removed_ids = {entry["draft_id"] for entry in removed if entry.get("draft_id")}
                    still_used = {entry.get("draft_id") for entry in data["all_draft_store"]}
                    obsolete = removed_ids - still_used
                    data["draft_ids"] = [item for item in ids if not isinstance(item, str) or item not in obsolete]
                index_update = jbytes(data)
        check(cancel)
        if editor_running():
            raise EditorOpen("剪映仍在运行")
        if original is not None and index.read_bytes() != original:
            raise DraftError("剪映草稿列表刚刚发生变化")
        bin_root = safe_join(root, ".huahua-草稿回收")
        bin_root.mkdir(exist_ok=True)
        entry = safe_join(bin_root, uuid.uuid4().hex)
        entry.mkdir()
        recovered = safe_join(entry, src.name)
        if index_update is not None:
            atomic(safe_join(entry, "剪映索引备份.json"), original)
        os.rename(src, recovered)
        try:
            if index_update is not None:
                atomic(index, index_update)
        except Exception:
            os.rename(recovered, src)
            raise
        return recovered


def cleanup_queued(request, cancel):
    queue = Path(request["cleanupQueue"])
    if not queue.is_dir():
        return dict(rows=[], waiting=0)
    rows = []
    def receipts():
        return sorted(p for p in queue.iterdir() if p.suffix in {".json", ".verified"} and p.is_file())
    with lock(safe_join(queue, ".清理锁"), cancel):
        for path in receipts():
            if editor_running() or cancel and cancel.exists():
                break
            result = dict(name=path.name, source="", removed=False)
            try:
                receipt = read(path)
                if receipt["user"] != request["user"]:
                    continue
                source = Path(receipt["source"])
                result.update(name=receipt["name"], source=str(source))
                output(dict(progress="正在复核待清理草稿 · " + receipt["name"]))
                if not source.exists():
                    raise DraftError("本机源草稿已移走")
                library = layout(Path(receipt["library"]))
                with lock(safe_join(library, ".上传锁"), cancel):
                    _, folder, record = selected_version(receipt)
                    if (record["fingerprint"] != receipt["fingerprint"] or record["user"] != receipt["user"]
                            or cleanup_blockers(record, receipt["files"])):
                        raise DraftError("共享草稿记录已变化或需核对")
                    for rel, info in record["files"].items():
                        verify(safe_join(folder, "草稿/" + rel), info, cancel)
                    for asset, info in record["assets"].items():
                        verify(asset_file(library, folder, record, asset), info, cancel)
                    recovered = recycle_local(receipt, cancel)
                result.update(removed=True, cleanup=f"已移入可恢复目录：{recovered}")
            except (EditorOpen, InterruptedError):
                break
            except OSError as error:
                result.update(cleanupPending=True, cleanup=f"等待共享盘或文件恢复，稍后自动复核：{error}")
                rows.append(result)
                continue
            except (DraftError, ValueError, KeyError, TypeError, subprocess.SubprocessError) as error:
                result["cleanup"] = f"本地草稿保留：{error}"
            path.unlink()
            rows.append(result)
        summary = dict(rows=rows, waiting=len(receipts()))
        if rows:
            previous = safe_join(queue, "last-cleanup.result")
            atomic(previous, jbytes(summary))
        return summary


def search(request, cancel):
    found, unavailable, seen = [], [], {}
    for address in request["locations"]:
        check(cancel)
        try:
            root = Path(address).resolve(strict=True)
            libraries = [layout(root)]
            if root.name.casefold() != LIB.casefold():
                # A group directory can be added once; inspect immediate project folders only.
                for sub in root.iterdir():
                    check(cancel)
                    if sub.name.casefold() != LIB.casefold() and sub.is_dir() and not reparse(sub):
                        libraries.append(safe_join(sub, LIB))
            for library in libraries:
                if not library.is_dir():
                    continue
                key = str(library).casefold()
                if key in seen:
                    for item in seen[key]:
                        item["locations"].append(address)
                    continue
                seen[key] = []
                for version, record in version_rows(library):
                    check(cancel)
                    try:
                        names = {k: record[k] for k in ("id", "series", "drama", "episode", "name", "user", "author",
                                                       "created", "duration", "version", "warnings")}
                        names.update(library=str(library), folder=str(version), locations=[address])
                        if any(not present(safe_join(version, "草稿/" + rel), info) for rel, info in record["files"].items()) or any(
                            not ASSET_NAME.fullmatch(a) or not present(asset_file(library, version, record, a), info)
                            for a, info in record["assets"].items()):
                            names["state"] = "待补文件"
                        else:
                            names["state"] = "有资源需核对" if record["warnings"] else "文件齐全"
                        found.append(names)
                        seen[key].append(names)
                    except (DraftError, OSError, KeyError, ValueError, TypeError, AttributeError, IndexError):
                        continue
        except (OSError, DraftError):
            unavailable.append(address)
    return dict(rows=sorted(found, key=lambda row: row["created"], reverse=True), unavailable=unavailable)


def selected_version(request):
    library = layout(Path(request["library"]))
    series, version = request["series"], request["id"]
    if not re.fullmatch(r"[a-f0-9]{24}", series) or not re.fullmatch(r"[a-f0-9]{32}", version):
        raise DraftError("版本记录无效，请重新搜索。")
    matches = [(folder, record) for folder, record in version_rows(library, series) if record["id"] == version]
    if len(matches) != 1:
        raise DraftError("无法唯一找到该版本，请重新搜索。")
    folder, record = matches[0]
    return library, folder, record


def rename_version(request, cancel):
    library = layout(Path(request["library"]))
    with lock(safe_join(library, ".上传锁"), cancel):
        _, folder, record = selected_version(request)
        if record["user"] != request["user"]:
            raise DraftError("只能改名自己上传的版本。")
        name = clean_name(request["name"])
        renamed = record["name"] != name
        migrate_assets = record.get("asset_location") != "version"
        if migrate_assets:
            for asset, info in record["assets"].items():
                check(cancel)
                copy_verified(asset_file(library, folder, record, asset), safe_join(folder, "素材/" + asset), info, cancel)
            record["asset_location"] = "version"
        if renamed:
            record["name"] = name
            record["renamed"] = time.time()
        target = folder if folder.parent.name == record["name"] else named_version(library, record["name"], record["version"])
        if target != folder:
            os.rename(folder, target)
        try:
            if renamed or migrate_assets:
                atomic(safe_join(target, "记录.json"), jbytes(record))
        except Exception:
            if target != folder:
                os.rename(target, folder)
            raise
        if target != folder:
            with contextlib.suppress(OSError):
                folder.parent.rmdir()
    return {"name": record["name"], "folder": str(target)}


def export_copy(request, cancel):
    library, version, record = selected_version(request)
    root = Path(request["target"]).resolve(strict=True)
    if not root.is_dir() or contains(library, root) or contains(root, library):
        raise DraftError("请选择剪映的本机草稿目录，或共享库之外的离线目录。")
    if request.get("register") and (str(root).startswith("\\\\") or reparse(root)):
        raise DraftError("请使用本机剪映草稿目录。")
    name = clean_name(record["name"])
    uid = str(uuid.uuid4()).upper()
    project_files = record["files"]
    documents = set(record["documents"])
    source = safe_join(version, "草稿")
    local_assets = bool(request.get("offline")) or record.get("asset_location") == "version"
    encrypted = set(record.get("encrypted", []))
    codec = codec_for(request)
    if encrypted and not codec:
        raise DraftError("此版本是加密草稿。请先选择与目标剪映匹配的程序目录。")
    if not documents <= set(project_files) or "draft_meta_info.json" not in documents or not any(n in documents for n in CONTENT):
        raise DraftError("此版本缺少工程结构，无法调用。")
    if request.get("register") and editor_running():
        raise DraftError("请先保存并退出剪映，再点「在剪映中编辑」，避免剪映退出时覆盖草稿列表。")
    stage = safe_join(root, ".huahua-" + uuid.uuid4().hex)
    with lock(safe_join(root, ".huahua-草稿锁"), cancel):
        target = safe_join(root, name)
        ordinal = 1
        while target.exists():
            ordinal += 1
            target = safe_join(root, f"{name} ({ordinal})")
        stage.mkdir()
        try:
            warnings = set(record["warnings"])
            def restore(data):
                if isinstance(data, dict):
                    return {k: restore(v) for k, v in data.items()}
                if isinstance(data, list):
                    return [restore(v) for v in data]
                if not isinstance(data, str):
                    return data
                if data.startswith(INNER):
                    rel = data[len(INNER):]
                    if rel not in project_files and not any(f.startswith(rel + "/") for f in project_files):
                        raise DraftError("草稿内部素材记录不完整。")
                    return safe_join(target, rel).as_posix()
                if data.startswith(BUILTIN):
                    rel = data[len(BUILTIN):]
                    editor = request.get("editor")
                    resource = safe_join(Path(editor), rel) if editor else None
                    if resource is not None and resource.exists():
                        return resource.as_posix()
                    warnings.add("目标剪映版本缺少内置资源：" + rel)
                    return ""
                if data.startswith(CACHE):
                    rel = data[len(CACHE):]
                    cache_root = Path(os.environ["LOCALAPPDATA"]) / "JianyingPro/User Data/Cache"
                    local = safe_join(cache_root, rel)
                    return local.as_posix() if local.exists() else ""
                if data.startswith(ASSET):
                    asset = data[len(ASSET):]
                    if asset not in record["assets"] or not ASSET_NAME.fullmatch(asset):
                        raise DraftError("草稿外部素材记录不完整。")
                    return (safe_join(target, "归集素材/" + asset) if local_assets else
                            asset_file(library, version, record, asset)).as_posix()
                return data

            for asset, info in record["assets"].items():
                check(cancel)
                if not ASSET_NAME.fullmatch(asset):
                    raise DraftError("共享素材标识无效。")
                path = asset_file(library, version, record, asset)
                output(dict(progress="正在核对素材 · " + asset[:12]))
                if local_assets:
                    copy_verified(path, safe_join(stage, "归集素材/" + asset), info, cancel)
                else:
                    verify(path, info, cancel)
            now = time.time_ns() // 1000
            meta = None
            for rel, info in project_files.items():
                check(cancel)
                path = safe_join(source, rel)
                dest = safe_join(stage, rel)
                if rel not in documents:
                    copy_verified(path, dest, info, cancel)
                    continue
                verify(path, info, cancel)
                doc = restore(read(path))
                if rel in CONTENT:
                    doc["id"] = uid
                    doc["name"] = target.name
                if rel == "draft_meta_info.json":
                    doc.update(draft_id=uid, draft_name=target.name, draft_fold_path=str(target),
                               draft_root_path=str(root), draft_is_invisible=False, tm_draft_create=now,
                               tm_draft_modified=now, tm_draft_removed=0, draft_json_file=str(target / next(
                                   item for item in CONTENT if item in documents)))
                    if (source / "draft_cover.jpg").is_file():
                        doc["draft_cover"] = str(target / "draft_cover.jpg")
                    meta = doc
                dest.parent.mkdir(parents=True, exist_ok=True)
                if rel in encrypted:
                    raw = dest.with_name("." + dest.name + ".plain")
                    raw.write_bytes(jbytes(doc))
                    try:
                        run([codec[0], "-ec", raw, "--jy-dir", codec[1], "-o", dest])
                        reread, _ = read_document(dest, codec)
                        if reread != doc:
                            raise DraftError(f"加密草稿回读不一致：{rel}")
                    finally:
                        raw.unlink(missing_ok=True)
                else:
                    atomic(dest, jbytes(doc))
            check(cancel)
            if request.get("register") and editor_running():
                raise DraftError("剪映刚刚启动。请保存退出剪映，再调用草稿。")
            os.rename(stage, target)
            try:
                if request.get("register"):
                    register(root, meta)
            except Exception:
                os.rename(target, stage)
                raise
        finally:
            if stage.is_dir():
                shutil.rmtree(stage)
    return dict(path=str(target), name=target.name, warnings=sorted(warnings))


def editor_running():
    result = subprocess.run(["tasklist", "/FI", "IMAGENAME eq JianyingPro.exe", "/FO", "CSV", "/NH"],
                            capture_output=True, timeout=10, check=True, creationflags=subprocess.CREATE_NO_WINDOW)
    return b'"jianyingpro.exe"' in result.stdout.lower()


def register(root, meta):
    index = safe_join(root, "root_meta_info.json")
    if index.exists():
        original = index.read_bytes()
        data = json.loads(original.decode("utf-8-sig"))
        if not isinstance(data.get("all_draft_store"), list):
            raise DraftError("剪映草稿列表结构不兼容，原列表已保留。")
    else:
        original = None
        data = dict(all_draft_store=[], draft_ids=[], root_path=str(root))
    keys = ("draft_cloud_last_action_download draft_cloud_purchase_info draft_cloud_template_id draft_cloud_tutorial_info "
            "draft_cloud_videocut_purchase_info draft_cover draft_fold_path draft_id draft_is_ai_shorts draft_is_invisible "
            "draft_json_file draft_name draft_new_version draft_root_path draft_timeline_materials_size draft_type "
            "tm_draft_cloud_completed tm_draft_cloud_modified tm_draft_create tm_draft_modified tm_draft_removed tm_duration").split()
    entry = {key: meta[key] for key in keys if key in meta}
    data["all_draft_store"].insert(0, entry)
    ids = data.get("draft_ids")
    if isinstance(ids, list) and all(isinstance(x, str) for x in ids):
        ids.insert(0, meta["draft_id"])
    if original is not None:
        backup = safe_join(root, ".huahua-索引备份")
        backup.mkdir(exist_ok=True)
        atomic(backup / (uuid.uuid4().hex + ".json"), original)
        if index.read_bytes() != original:
            raise DraftError("剪映草稿列表刚被修改，请退出剪映后重试。")
    atomic(index, jbytes(data))


def main(request):
    action = request["action"]
    cancel = Path(request["cancel"]) if request.get("cancel") else None
    if action == "scan":
        return lookup_drafts(Path(request["source"]))
    if action == "search":
        return search(request, cancel)
    if action == "rename":
        return rename_version(request, cancel)
    if action == "open":
        return export_copy(request, cancel)
    if action == "cleanup":
        return cleanup_queued(request, cancel)
    if action == "upload":
        rows = request["rows"]
        if not rows:
            raise DraftError("请勾选要上传的草稿。")
        keys = set()
        for row in rows:
            episode, drama, _ = upload_names(row, request)
            key = series_key(drama, episode)
            if key in keys:
                label = f"{drama} {display_episode(episode)}" if episode else drama
                raise DraftError(f"本次勾选了重复的草稿：{label}，请核对选择。")
            keys.add(key)
        result = []
        verified = failed = 0
        batch_total = request.get("batchTotal", len(rows))
        prior_verified = request.get("verifiedBefore", 0)
        journal = Path(request["resultPath"]) if request.get("resultPath") else None
        for i, row in enumerate(rows, 1):
            name = Path(row["path"]).name
            output(dict(progress=f"检查本轮第 {i}/{len(rows)} 份 · 本批已校验 {prior_verified + verified}/{batch_total} · 待补 {failed} · {name}"))
            try:
                item = upload(row, request, cancel)
                verified += 1
            except InterruptedError as exc:
                item = dict(name=name, state="已暂停", error=str(exc))
            except (OSError, DraftError, ValueError, subprocess.SubprocessError) as exc:
                item = dict(name=name, state="未完成", error=str(exc))
                failed += 1
            item.setdefault("source", row["path"])
            result.append(item)
            if journal is not None:
                atomic(journal, jbytes(result))
            if item["state"] == "已暂停":
                break
        return result
    raise DraftError("操作无法识别。")


if __name__ == "__main__":
    try:
        output(dict(result=main(read(Path(sys.argv[1])))))
    except Exception as error:
        output(dict(error=str(error)))
        sys.exit(1)
