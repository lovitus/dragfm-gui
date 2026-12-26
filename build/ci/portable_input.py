"""Real desktop input adapter for the disposable cross-platform smoke fixture.

The macOS path reuses the full native suite's process-owned window mapping,
focus checks and Quartz drag events. Other platforms retain their existing
PyAutoGUI adapter. There is no synthetic DOM input fallback.
"""

from __future__ import annotations

import math
import os
import sys
import time
from pathlib import Path
from typing import Any


class PortableInput:
    def __init__(self, evidence: Path) -> None:
        if os.environ.get("GITHUB_ACTIONS") != "true":
            raise RuntimeError("cross-platform OS input is restricted to GitHub-hosted runners")
        self.native = None
        if sys.platform == "darwin":
            from native_input import NativeInput

            self.native = NativeInput(evidence)
            self.ui = self.native.ui
            self.counts = self.native.counts
        else:
            if os.name == "nt":
                try:
                    import ctypes

                    # Configure Per-Monitor V2 DPI awareness BEFORE importing
                    # pyautogui, because pyautogui calls SetProcessDPIAware()
                    # on import and locks the process to System DPI awareness.
                    try:
                        ctypes.windll.user32.SetProcessDpiAwarenessContext(ctypes.c_void_p(-4))
                    except Exception:
                        ctypes.windll.user32.SetProcessDPIAware()
                except Exception:
                    pass
            import pyautogui

            self.ui = pyautogui
            self.counts: dict[str, int] = {}
            self.last_windows_geometry: dict[str, Any] | None = None
        self.ui.PAUSE = 0.08
        self.ui.FAILSAFE = True
        self.down = False
        size = self.ui.size()
        self.screen_size = {"width": int(size.width), "height": int(size.height)}

    def prepare_display(self) -> None:
        if self.native is not None:
            self.native.prepare_display()
            bounds = self.native.quartz.CGDisplayBounds(self.native.quartz.CGMainDisplayID())
            self.screen_size = {"width": int(bounds.size.width), "height": int(bounds.size.height)}

    def restore_display(self) -> None:
        if self.native is not None:
            self.native.restore_display()

    def _windows_point(self, process: Any, request: dict[str, Any]) -> tuple[int, int] | None:
        if os.name != "nt" or process is None:
            return None
        import ctypes
        from ctypes import wintypes
        point = request.get("point")
        viewport = request.get("viewport")
        if not isinstance(point, dict) or not isinstance(viewport, dict):
            return None
        px, py = point.get("x"), point.get("y")
        vw, vh = viewport.get("width"), viewport.get("height")
        if not all(isinstance(v, (int, float)) and math.isfinite(v) for v in (px, py, vw, vh)) or vw <= 0 or vh <= 0:
            return None
        user32 = ctypes.windll.user32
        hwnds: list[int] = []
        enum_proc = ctypes.WINFUNCTYPE(wintypes.BOOL, wintypes.HWND, wintypes.LPARAM)

        def callback(hwnd: int, _lparam: int) -> bool:
            if not user32.IsWindowVisible(hwnd):
                return True
            pid = wintypes.DWORD()
            user32.GetWindowThreadProcessId(hwnd, ctypes.byref(pid))
            if pid.value == process.pid:
                rc = wintypes.RECT()
                if user32.GetClientRect(hwnd, ctypes.byref(rc)) and (rc.right - rc.left) >= 600 and (rc.bottom - rc.top) >= 400:
                    hwnds.append(hwnd)
            return True

        user32.EnumWindows(enum_proc(callback), 0)
        if not hwnds:
            return None
        hwnd = hwnds[0]
        # Never restore/activate the window while a left mouse button is held
        # down: calling ShowWindow/SetForegroundWindow mid-drag can trigger
        # WM_CAPTURECHANGED / lostpointercapture in WebView2 on Windows 11.
        if not self.down and user32.GetForegroundWindow() != hwnd:
            user32.ShowWindow(hwnd, 9)
            user32.BringWindowToTop(hwnd)
            user32.SetForegroundWindow(hwnd)
            time.sleep(0.1)
        rc = wintypes.RECT()
        user32.GetClientRect(hwnd, ctypes.byref(rc))
        origin = wintypes.POINT(0, 0)
        user32.ClientToScreen(hwnd, ctypes.byref(origin))
        scale_x = (rc.right - rc.left) / float(vw)
        scale_y = (rc.bottom - rc.top) / float(vh)
        x = round(origin.x + float(px) * scale_x)
        y = round(origin.y + float(py) * scale_y)
        size = self.ui.size()
        self.last_windows_geometry = {
            "hwnd": int(hwnd),
            "hwndCount": len(hwnds),
            "origin": [int(origin.x), int(origin.y)],
            "client": [int(rc.right - rc.left), int(rc.bottom - rc.top)],
            "viewport": [vw, vh],
            "mapped": [x, y],
            "screen": [int(size.width), int(size.height)],
            "foregroundMatches": bool(user32.GetForegroundWindow() == hwnd),
        }
        if not (0 <= x < size.width and 0 <= y < size.height):
            raise ValueError(f"native input coordinate is outside the Windows screen: {x},{y} on {size.width}x{size.height}")
        return x, y

    def _point(self, process: Any, request: dict[str, Any]) -> tuple[int, int]:
        win_pt = self._windows_point(process, request)
        if win_pt is not None:
            return win_pt
        x, y = request.get("screenX"), request.get("screenY")
        if not isinstance(x, (int, float)) or not isinstance(y, (int, float)):
            raise ValueError("native input request has no absolute screen coordinate")
        if not math.isfinite(x) or not math.isfinite(y):
            raise ValueError("native input coordinate is not finite")
        size = self.ui.size()
        if not (0 <= x < size.width and 0 <= y < size.height):
            raise ValueError(f"native input coordinate is outside the screen: {x},{y} on {size.width}x{size.height}")
        return round(x), round(y)

    def perform(self, process: Any, request: dict[str, Any]) -> None:
        if self.native is not None:
            # The existing adapter validates this exact Popen target and maps
            # viewport points through its actual native window, not WebKit's
            # unsupported outerWidth/outerHeight properties.
            self.native.perform(process, request)
            return
        action = request.get("action")
        point = self._point(process, request) if action not in {"keys", "text"} else None
        if action == "click":
            if self.down:
                raise ValueError("cannot click while a drag button is held")
            self.ui.click(*point)
        elif action == "double-click":
            if self.down:
                raise ValueError("cannot double-click while a drag button is held")
            self.ui.doubleClick(*point, interval=0.1, button="left")
        elif action == "down":
            if self.down:
                raise ValueError("left button is already held")
            self.ui.moveTo(*point, duration=0.15)
            time.sleep(0.08)
            self.ui.mouseDown(button="left")
            time.sleep(0.1)
            self.down = True
        elif action == "drag":
            if not self.down:
                raise ValueError("drag requires a held left button")
            cur_x, cur_y = self.ui.position()
            # Nudge past the 7px drag-start threshold inside the source viewport
            # first so pointer capture engages cleanly before moving across panes.
            dx = point[0] - cur_x
            dy = point[1] - cur_y
            dist = math.hypot(dx, dy)
            if dist > 24:
                nudge_x = round(cur_x + dx * (16.0 / dist))
                nudge_y = round(cur_y + dy * (16.0 / dist))
                self.ui.moveTo(nudge_x, nudge_y, duration=0.12)
            mid_x = round((cur_x + point[0]) / 2)
            mid_y = round((cur_y + point[1]) / 2)
            self.ui.moveTo(mid_x, mid_y, duration=0.25)
            self.ui.moveTo(*point, duration=0.25)
            time.sleep(0.08)
        elif action == "up":
            if not self.down:
                raise ValueError("release requires a held left button")
            self.ui.moveTo(*point, duration=0.12)
            self.ui.mouseUp(button="left")
            self.down = False
        elif action == "scroll":
            clicks = request.get("clicks")
            if self.down or type(clicks) is not int or not 1 <= abs(clicks) <= 8:
                raise ValueError("invalid native scroll request")
            self.ui.moveTo(*point, duration=0.08)
            self.ui.scroll(clicks)
        elif action == "keys":
            keys = request.get("keys")
            allowed = {"command", "ctrl", "shift", "left", "right", "backspace", "enter", "tab", "esc", "a", "d", "h", "t", "q"}
            if not isinstance(keys, list) or not 1 <= len(keys) <= 3 or not all(key in allowed for key in keys):
                raise ValueError("invalid native key request")
            self.ui.hotkey(*keys)
        elif action == "text":
            text = request.get("text")
            if not isinstance(text, str) or not 0 < len(text) <= 2048 or any(ord(char) < 32 or ord(char) > 126 for char in text):
                raise ValueError("invalid native text request")
            self.ui.write(text, interval=0.02)
        else:
            raise ValueError(f"unsupported native input action: {action}")
        self.counts[action] = self.counts.get(action, 0) + 1

    def close(self) -> None:
        if self.native is not None:
            self.native.close()
            return
        if not self.down:
            return
        self.ui.mouseUp(button="left")
        self.down = False
        self.counts["owned-release-posts"] = self.counts.get("owned-release-posts", 0) + 1
