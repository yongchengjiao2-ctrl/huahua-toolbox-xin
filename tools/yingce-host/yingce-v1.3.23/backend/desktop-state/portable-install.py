"""Trusted release installation using bundled Python and Windows long paths."""
import argparse
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import shutil
import zipfile
import sys

def native(path):
    path=os.path.abspath(path)
    if os.name=='nt' and not path.startswith('\\\\?\\'):
        return '\\\\?\\UNC\\'+path[2:] if path.startswith('\\\\') else '\\\\?\\'+path
    return path

def target(root,name):
    p=PurePosixPath(name)
    if p.is_absolute() or '..' in p.parts or '\\' in name or ':' in name:
        raise ValueError('Invalid release path: '+name)
    return native(os.path.join(root,*p.parts))

def digest(path):
    h=hashlib.sha256()
    with open(native(path),'rb') as f:
        while chunk:=f.read(4*1024*1024):h.update(chunk)
    return h.hexdigest()

def extract(archive,destination):
    os.makedirs(native(destination),exist_ok=True)
    with zipfile.ZipFile(native(archive)) as z:
        if len(z.namelist())!=len(set(z.namelist())):raise ValueError('Duplicate release entries')
        for i,item in enumerate(z.infolist()):
            path=target(destination,item.filename)
            if item.is_dir():os.makedirs(path,exist_ok=True);continue
            os.makedirs(os.path.dirname(path),exist_ok=True)
            with z.open(item) as src,open(path,'wb') as dst:shutil.copyfileobj(src,dst,4*1024*1024)
            if i%5000==0:print('Extracting release:',i,flush=True)

def files(root):
    with open(target(root,'latest.json'),encoding='utf-8-sig') as f:manifest=json.load(f)
    if not manifest.get('files'):raise ValueError('Empty release manifest')
    for item in manifest['files']:
        name=item['path']
        if not name.startswith(('app/','runtime/','web/','backend/','plugin-packages/')) and name not in ('release.json','install.ps1','安装或更新.cmd','使用说明.md','update.cmd'):
            raise ValueError('Disallowed release path: '+name)
        target(root,name)
    return manifest['files']

def verify(root):
    entries=files(root)
    for i,item in enumerate(entries):
        if digest(target(root,item['path']))!=item['sha256']:raise ValueError('Release checksum mismatch: '+item['path'])
        if i%5000==0:print('Verifying release:',i,'/',len(entries),flush=True)

def install(root,destination):
    entries=files(root)
    for i,item in enumerate(entries):
        src=target(root,item['path']);dst=target(destination,item['path'])
        if os.path.isfile(dst) and digest(dst)==item['sha256']:continue
        os.makedirs(os.path.dirname(dst),exist_ok=True)
        temp=dst+'.installing';shutil.copyfile(src,temp)
        if digest(temp)!=item['sha256']:raise ValueError('Installed checksum mismatch: '+item['path'])
        os.replace(temp,dst)
        if i%5000==0:print('Installing release:',i,'/',len(entries),flush=True)

def plan(manifest_path):
    with open(native(manifest_path), encoding='utf-8-sig') as stream:
        manifest = json.load(stream)
    entries = {}
    seen = set()
    for item in manifest['files']:
        name = item['path']
        if not name.startswith(('app/', 'runtime/', 'web/', 'backend/', 'plugin-packages/')) and name not in (
                'release.json', 'install.ps1', '安装或更新.cmd', '使用说明.md', 'update.cmd'):
            raise ValueError('Disallowed release path: ' + name)
        target(os.curdir, name)
        if name != PurePosixPath(name).as_posix() or name.casefold() in seen:
            raise ValueError('Duplicate or non-canonical release path: ' + name)
        seen.add(name.casefold())
        entries[name] = item
    paths = manifest['delta']['paths']
    if not entries or not paths or len(paths) != len(set(paths)) or not set(paths) <= entries.keys():
        raise ValueError('Invalid changed-file list')
    return entries, set(paths)


def matches_base(manifest_path, base):
    entries, changed = plan(manifest_path)
    for name, item in entries.items():
        if name in changed:
            continue
        candidate = target(base, name)
        try:
            if os.stat(candidate).st_size != item['size'] or digest(candidate) != item['sha256']:
                return False
        except OSError:
            return False
    return True


def assemble_delta(manifest_path, delta, destination, base=None, base_archive=None):
    if bool(base) == bool(base_archive):
        raise ValueError('Supply exactly one base installation or base archive')
    entries, changed = plan(manifest_path)
    with zipfile.ZipFile(native(delta)) as patch:
        if len(patch.namelist()) != len(changed) or set(patch.namelist()) != changed:
            raise ValueError('Delta archive does not match the manifest')
        old = zipfile.ZipFile(native(base_archive)) if base_archive else None
        try:
            if old and len(old.namelist()) != len(set(old.namelist())):
                raise ValueError('Duplicate base archive paths')
            for index, (name, item) in enumerate(entries.items()):
                archive = patch if name in changed else old
                src = archive.open(name) if archive else open(target(base, name), 'rb')
                dst = target(destination, name)
                os.makedirs(os.path.dirname(dst), exist_ok=True)
                with src, open(dst, 'wb') as out:
                    sha = hashlib.sha256()
                    size = 0
                    while chunk := src.read(4 * 1024 * 1024):
                        size += len(chunk)
                        if size > item['size']:
                            raise ValueError('Invalid release file size: ' + name)
                        sha.update(chunk)
                        out.write(chunk)
                if size != item['size'] or sha.hexdigest() != item['sha256']:
                    raise ValueError('Release checksum mismatch: ' + name)
                if index % 5000 == 0:
                    print('Assembling verified release:', index, '/', len(entries), flush=True)
        finally:
            if old:
                old.close()
    shutil.copyfile(native(manifest_path), target(destination, 'latest.json'))


if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('action', choices=['extract', 'verify', 'install', 'match-base', 'assemble-delta'])
    parser.add_argument('--root')
    parser.add_argument('--archive')
    parser.add_argument('--destination')
    parser.add_argument('--manifest')
    parser.add_argument('--base')
    parser.add_argument('--base-archive')
    args = parser.parse_args()
    if args.action == 'match-base':
        sys.exit(0 if matches_base(args.manifest, args.base) else 3)
    elif args.action == 'assemble-delta':
        assemble_delta(args.manifest, args.archive, args.root, args.base, args.base_archive)
    elif args.action == 'extract':
        extract(args.archive, args.root)
    elif args.action == 'verify':
        verify(args.root)
    else:
        install(args.root, args.destination)
