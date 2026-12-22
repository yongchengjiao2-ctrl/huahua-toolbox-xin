"""Local Windows review launcher, packaged beside core-engine.exe and admin/."""
from pathlib import Path
import json
import os
import secrets
import socket
import sys
import subprocess
import tempfile
import time
import urllib.request

from playwright.sync_api import sync_playwright

base = Path(__file__).resolve().parent
drafts = Path(os.environ["LOCALAPPDATA"]) / "HuahuaAdminReview"
drafts.mkdir(exist_ok=True)
http = urllib.request.build_opener(urllib.request.ProxyHandler({}))


def review():
    with tempfile.TemporaryDirectory(dir=drafts) as tmp:
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 19486))
            addr = "127.0.0.1:" + str(sock.getsockname()[1])
        url = "http://" + addr
        env = {k: v for k, v in os.environ.items() if not k.upper().startswith("HUAHUA_")}
        password = secrets.token_hex(24) + "aZ!8"
        env.update(HUAHUA_CUT_BILLING="0", HUAHUA_ADMIN_USER="reviewadmin",
                   HUAHUA_ADMIN_PASSWORD=password, NO_PROXY="127.0.0.1")
        data = drafts / "operations"
        if not data.exists():
            import shutil
            previous = drafts / "sandbox" / "cut-gateway" / "channels.json"
            if previous.is_file():
                target = data / "cut-gateway"
                target.mkdir(parents=True, exist_ok=True)
                shutil.copyfile(previous, target / "channels.json")
        proc = subprocess.Popen([base / "core-engine.exe", "--mode", "server", "--addr", addr,
                                 "--data-dir", data, "--admin-dir", base / "admin",
                                 "--web-dir", tmp], cwd=tmp, env=env,
                                creationflags=subprocess.CREATE_NO_WINDOW,
                                stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        try:
            for _ in range(100):
                if proc.poll() is not None:
                    raise RuntimeError("Review server startup failed")
                try:
                    with http.open(url + "/api/v1/cut/ai/catalog", timeout=1) as reply:
                        if json.load(reply).get("billingLocked") is True:
                            break
                except OSError:
                    pass
                time.sleep(.15)
            else:
                raise RuntimeError("Billing lock not confirmed")
            with sync_playwright() as pw:
                browser = pw.chromium.launch(headless=False, args=["--start-maximized"])
                page = browser.new_page(no_viewport=True)
                page.add_init_script("localStorage.setItem('hh-admin-theme','night')")
                page.goto(url + "/admin/", wait_until="domcontentloaded")
                if not page.url.startswith(url + "/admin/") or proc.poll() is not None:
                    raise RuntimeError("Unexpected review page")
                page.locator("#gateUsername").fill("reviewadmin")
                page.locator("#gatePassword").fill(password)
                page.locator("#gateLoginBtn").click()
                page.locator("#adminShell").wait_for(state="visible")
                if page.locator("#mobileMenuBtn").is_visible():
                    page.locator("#mobileMenuBtn").click()
                if "--skills" in sys.argv:
                    page.locator('[data-tab="skills"]').click()
                    page.locator("#esSave").wait_for()
                else:
                    page.locator("#modelConnections").click()
                    page.locator("#lock", has_text="计费已锁定").wait_for()
                while not page.is_closed() and browser.is_connected():
                    try:
                        page.wait_for_timeout(900)
                    except Exception:
                        if not page.is_closed() and browser.is_connected():
                            raise
                browser.close()
        finally:
            proc.terminate()
            proc.wait(timeout=10)


if __name__ == "__main__":
    import ctypes
    kernel = ctypes.windll.kernel32
    kernel.CreateMutexW.restype = ctypes.c_void_p
    handle = kernel.CreateMutexW(None, False, "Local\\HuahuaOperationsReview12")
    if kernel.GetLastError() == 183:
        ctypes.windll.user32.MessageBoxW(None, "验收后台已打开，请在左侧选择「剪辑 Skill」或「渠道管理」。", "花花站长后台", 64)
    else:
        try:
            review()
        except Exception as exc:
            ctypes.windll.user32.MessageBoxW(None, "请检查本机验收环境和浏览器。" + type(exc).__name__, "站长后台 · 免扣费验收", 16)
