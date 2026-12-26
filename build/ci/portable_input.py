"""Real desktop input adapter for the disposable cross-platform smoke fixture.

The macOS path reuses the full native suite's process-owned window mapping,
focus checks and Quartz drag events. Windows uses typed 64-bit Win32 SendInput
and AttachThreadInput foreground activation. Linux retains its X11 PyAutoGUI
adapter. There is no synthetic DOM input fallback.
"""

from __future__ import annotations

import math
import os
import platform
import sys
import time
from pathlib import Path
from typing import Any


if os.name == "nt":
    import ctypes
    from ctypes import wintypes

    class _MOUSEINPUT(ctypes.Structure):
        _fields_ = [
            ("dx", wintypes.LONG),
            ("dy", wintypes.LONG),
            ("mouseData", wintypes.DWORD),
            ("dwFlags", wintypes.DWORD),
            ("time", wintypes.DWORD),
            ("dwExtraInfo", ctypes.c_size_t),
        ]

    class _KEYBDINPUT(ctypes.Structure):
        _fields_ = [
            ("wVk", wintypes.WORD),
            ("wScan", wintypes.WORD),
            ("dwFlags", wintypes.DWORD),
            ("time", wintypes.DWORD),
            ("dwExtraInfo", ctypes.c_size_t),
        ]

    class _HARDWAREINPUT(ctypes.Structure):
        _fields_ = [
            ("uMsg", wintypes.DWORD),
            ("wParamL", wintypes.WORD),
            ("wParamH", wintypes.WORD),
        ]

    class _INPUT_UNION(ctypes.Union):
        _fields_ = [
            ("mi", _MOUSEINPUT),
            ("ki", _KEYBDINPUT),
            ("hi", _HARDWAREINPUT),
        ]

    class _INPUT(ctypes.Structure):
        _fields_ = [
            ("type", wintypes.DWORD),
            ("union", _INPUT_UNION),
        ]

    _INPUT_MOUSE = 0
    _INPUT_KEYBOARD = 1
    _MOUSEEVENTF_MOVE = 0x0001
    _MOUSEEVENTF_LEFTDOWN = 0x0002
    _MOUSEEVENTF_LEFTUP = 0x0004
    _MOUSEEVENTF_WHEEL = 0x0800
    _MOUSEEVENTF_ABSOLUTE = 0x8000
    _KEYEVENTF_KEYUP = 0x0002
    _KEYEVENTF_UNICODE = 0x0004
    _HWND_TOPMOST = ctypes.c_void_p(-1)
    _SWP_NOSIZE = 0x0001
    _SWP_NOMOVE = 0x0002
    _SWP_SHOWWINDOW = 0x0040
    _GA_ROOT = 2

    _WIN_VK = {
        "ctrl": 0x11,
        "shift": 0x10,
        "left": 0x25,
        "right": 0x27,
        "backspace": 0x08,
        "enter": 0x0D,
        "tab": 0x09,
        "esc": 0x1B,
        "a": 0x41,
        "d": 0x44,
        "h": 0x48,
        "t": 0x54,
        "q": 0x51,
    }


def _configure_win32() -> tuple[Any, Any]:
    user32 = ctypes.WinDLL("user32", use_last_error=True)
    kernel32 = ctypes.WinDLL("kernel32", use_last_error=True)

    user32.GetForegroundWindow.argtypes = []
    user32.GetForegroundWindow.restype = wintypes.HWND
    user32.SetForegroundWindow.argtypes = [wintypes.HWND]
    user32.SetForegroundWindow.restype = wintypes.BOOL
    user32.ShowWindow.argtypes = [wintypes.HWND, ctypes.c_int]
    user32.ShowWindow.restype = wintypes.BOOL
    user32.BringWindowToTop.argtypes = [wintypes.HWND]
    user32.BringWindowToTop.restype = wintypes.BOOL
    user32.SetWindowPos.argtypes = [
        wintypes.HWND, ctypes.c_void_p, ctypes.c_int, ctypes.c_int,
        ctypes.c_int, ctypes.c_int, wintypes.UINT,
    ]
    user32.SetWindowPos.restype = wintypes.BOOL
    user32.GetWindowThreadProcessId.argtypes = [wintypes.HWND, ctypes.POINTER(wintypes.DWORD)]
    user32.GetWindowThreadProcessId.restype = wintypes.DWORD
    user32.AttachThreadInput.argtypes = [wintypes.DWORD, wintypes.DWORD, wintypes.BOOL]
    user32.AttachThreadInput.restype = wintypes.BOOL
    user32.IsWindowVisible.argtypes = [wintypes.HWND]
    user32.IsWindowVisible.restype = wintypes.BOOL
    user32.GetClientRect.argtypes = [wintypes.HWND, ctypes.POINTER(wintypes.RECT)]
    user32.GetClientRect.restype = wintypes.BOOL
    user32.ClientToScreen.argtypes = [wintypes.HWND, ctypes.POINTER(wintypes.POINT)]
    user32.ClientToScreen.restype = wintypes.BOOL
    user32.GetCursorPos.argtypes = [ctypes.POINTER(wintypes.POINT)]
    user32.GetCursorPos.restype = wintypes.BOOL
    user32.SetCursorPos.argtypes = [ctypes.c_int, ctypes.c_int]
    user32.SetCursorPos.restype = wintypes.BOOL
    user32.WindowFromPoint.argtypes = [wintypes.POINT]
    user32.WindowFromPoint.restype = wintypes.HWND
    user32.GetAncestor.argtypes = [wintypes.HWND, wintypes.UINT]
    user32.GetAncestor.restype = wintypes.HWND
    user32.GetClassNameW.argtypes = [wintypes.HWND, wintypes.LPWSTR, ctypes.c_int]
    user32.GetClassNameW.restype = ctypes.c_int
    user32.GetWindowTextW.argtypes = [wintypes.HWND, wintypes.LPWSTR, ctypes.c_int]
    user32.GetWindowTextW.restype = ctypes.c_int
    user32.GetSystemMetrics.argtypes = [ctypes.c_int]
    user32.GetSystemMetrics.restype = ctypes.c_int
    user32.SendInput.argtypes = [wintypes.UINT, ctypes.POINTER(_INPUT), ctypes.c_int]
    user32.SendInput.restype = wintypes.UINT
    user32.OpenInputDesktop.argtypes = [wintypes.DWORD, wintypes.BOOL, wintypes.DWORD]
    user32.OpenInputDesktop.restype = wintypes.HANDLE
    user32.CloseDesktop.argtypes = [wintypes.HANDLE]
    user32.CloseDesktop.restype = wintypes.BOOL
    user32.PostMessageW.argtypes = [wintypes.HWND, wintypes.UINT, wintypes.WPARAM, wintypes.LPARAM]
    user32.PostMessageW.restype = wintypes.BOOL

    kernel32.GetCurrentThreadId.argtypes = []
    kernel32.GetCurrentThreadId.restype = wintypes.DWORD
    kernel32.ProcessIdToSessionId.argtypes = [wintypes.DWORD, ctypes.POINTER(wintypes.DWORD)]
    kernel32.ProcessIdToSessionId.restype = wintypes.BOOL
    return user32, kernel32


def _win_window_info(user32: Any, hwnd: int | None) -> dict[str, Any]:
    if not hwnd:
        return {"hwnd": 0, "pid": 0, "class": "", "title": ""}
    pid = wintypes.DWORD()
    user32.GetWindowThreadProcessId(hwnd, ctypes.byref(pid))
    cls = ctypes.create_unicode_buffer(128)
    title = ctypes.create_unicode_buffer(128)
    user32.GetClassNameW(hwnd, cls, 128)
    user32.GetWindowTextW(hwnd, title, 128)
    return {"hwnd": int(hwnd), "pid": int(pid.value), "class": cls.value, "title": title.value}


class PortableInput:
    def __init__(self, evidence: Path) -> None:
        if os.environ.get("GITHUB_ACTIONS") != "true":
            raise RuntimeError("cross-platform OS input is restricted to GitHub-hosted runners")
        self.native = None
        self.last_windows_geometry: dict[str, Any] | None = None
        self._win_user32 = None
        self._win_kernel32 = None
        if sys.platform == "darwin":
            from native_input import NativeInput

            self.native = NativeInput(evidence)
            self.ui = self.native.ui
            self.counts = self.native.counts
        else:
            if os.name == "nt":
                try:
                    # Configure Per-Monitor V2 DPI awareness BEFORE importing
                    # pyautogui, because pyautogui calls SetProcessDPIAware()
                    # on import and locks the process to System DPI awareness.
                    try:
                        ctypes.windll.user32.SetProcessDpiAwarenessContext(ctypes.c_void_p(-4))
                    except Exception:
                        ctypes.windll.user32.SetProcessDPIAware()
                except Exception:
                    pass
                self._win_user32, self._win_kernel32 = _configure_win32()
            import pyautogui

            self.ui = pyautogui
            self.counts: dict[str, int] = {}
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
        elif os.name == "nt" and self._win_user32 is not None:
            fg = self._win_user32.GetForegroundWindow()
            info = _win_window_info(self._win_user32, fg)
            if info["class"] == "Windows.UI.Core.CoreWindow" and info["title"] == "Microsoft account":
                self._win_user32.PostMessageW(fg, 0x0010, 0, 0)
                time.sleep(0.3)

    def restore_display(self) -> None:
        if self.native is not None:
            self.native.restore_display()

    def _win_send_inputs(self, items: list[_INPUT]) -> int:
        assert self._win_user32 is not None
        arr = (_INPUT * len(items))(*items)
        ctypes.set_last_error(0)
        sent = int(self._win_user32.SendInput(len(items), arr, ctypes.sizeof(_INPUT)))
        err = ctypes.get_last_error()
        if self.last_windows_geometry is not None:
            self.last_windows_geometry["lastSendInput"] = {
                "requested": len(items),
                "sent": sent,
                "lastError": int(err),
            }
        return sent

    def _win_mouse_move(self, x: int, y: int) -> None:
        assert self._win_user32 is not None
        sw = max(2, int(self._win_user32.GetSystemMetrics(0)))
        sh = max(2, int(self._win_user32.GetSystemMetrics(1)))
        nx = round(x * 65535 / (sw - 1))
        ny = round(y * 65535 / (sh - 1))
        self._win_user32.SetCursorPos(int(x), int(y))
        inp = _INPUT(type=_INPUT_MOUSE)
        inp.union.mi = _MOUSEINPUT(
            dx=nx, dy=ny, mouseData=0,
            dwFlags=_MOUSEEVENTF_MOVE | _MOUSEEVENTF_ABSOLUTE,
            time=0, dwExtraInfo=0,
        )
        self._win_send_inputs([inp])

    def _win_mouse_move_smooth(self, target_x: int, target_y: int, duration: float) -> None:
        assert self._win_user32 is not None
        pt = wintypes.POINT()
        if self._win_user32.GetCursorPos(ctypes.byref(pt)):
            start_x, start_y = int(pt.x), int(pt.y)
        else:
            start_x, start_y = target_x, target_y
        steps = max(4, int(duration / 0.02))
        for i in range(1, steps + 1):
            frac = i / float(steps)
            self._win_mouse_move(
                round(start_x + (target_x - start_x) * frac),
                round(start_y + (target_y - start_y) * frac),
            )
            time.sleep(duration / steps)

    def _win_mouse_button(self, down: bool) -> None:
        inp = _INPUT(type=_INPUT_MOUSE)
        inp.union.mi = _MOUSEINPUT(
            dx=0, dy=0, mouseData=0,
            dwFlags=_MOUSEEVENTF_LEFTDOWN if down else _MOUSEEVENTF_LEFTUP,
            time=0, dwExtraInfo=0,
        )
        self._win_send_inputs([inp])

    def _win_activate(self, hwnd: int) -> None:
        assert self._win_user32 is not None and self._win_kernel32 is not None
        user32 = self._win_user32
        user32.ShowWindow(hwnd, 9)
        user32.SetWindowPos(
            hwnd, _HWND_TOPMOST, 0, 0, 0, 0,
            _SWP_NOMOVE | _SWP_NOSIZE | _SWP_SHOWWINDOW,
        )
        user32.BringWindowToTop(hwnd)
        user32.SetForegroundWindow(hwnd)
        if user32.GetForegroundWindow() != hwnd:
            fg = user32.GetForegroundWindow()
            cur_tid = self._win_kernel32.GetCurrentThreadId()
            target_tid = user32.GetWindowThreadProcessId(hwnd, None)
            fg_tid = user32.GetWindowThreadProcessId(fg, None) if fg else 0
            attached_fg = False
            attached_target = False
            try:
                if fg_tid and fg_tid != cur_tid:
                    attached_fg = bool(user32.AttachThreadInput(fg_tid, cur_tid, True))
                if target_tid and target_tid != cur_tid:
                    attached_target = bool(user32.AttachThreadInput(target_tid, cur_tid, True))
                user32.BringWindowToTop(hwnd)
                user32.SetForegroundWindow(hwnd)
            finally:
                if attached_target:
                    user32.AttachThreadInput(target_tid, cur_tid, False)
                if attached_fg:
                    user32.AttachThreadInput(fg_tid, cur_tid, False)
        time.sleep(0.1)

    def _windows_point(self, process: Any, request: dict[str, Any]) -> tuple[int, int] | None:
        if os.name != "nt" or process is None:
            return None
        assert self._win_user32 is not None and self._win_kernel32 is not None
        point = request.get("point")
        viewport = request.get("viewport")
        if not isinstance(point, dict) or not isinstance(viewport, dict):
            return None
        px, py = point.get("x"), point.get("y")
        vw, vh = viewport.get("width"), viewport.get("height")
        if not all(isinstance(v, (int, float)) and math.isfinite(v) for v in (px, py, vw, vh)) or vw <= 0 or vh <= 0:
            return None
        user32 = self._win_user32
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
        fg_before = _win_window_info(user32, user32.GetForegroundWindow())
        # Never restore/activate the window while a left mouse button is held
        # down: calling ShowWindow/SetForegroundWindow mid-drag can trigger
        # WM_CAPTURECHANGED / lostpointercapture in WebView2 on Windows 11.
        if not self.down and user32.GetForegroundWindow() != hwnd:
            self._win_activate(hwnd)
        rc = wintypes.RECT()
        user32.GetClientRect(hwnd, ctypes.byref(rc))
        origin = wintypes.POINT(0, 0)
        user32.ClientToScreen(hwnd, ctypes.byref(origin))
        scale_x = (rc.right - rc.left) / float(vw)
        scale_y = (rc.bottom - rc.top) / float(vh)
        x = round(origin.x + float(px) * scale_x)
        y = round(origin.y + float(py) * scale_y)
        size = self.ui.size()
        sid = wintypes.DWORD()
        self._win_kernel32.ProcessIdToSessionId(os.getpid(), ctypes.byref(sid))
        hdesk = user32.OpenInputDesktop(0, False, 0x0001)
        input_desktop_open = bool(hdesk)
        if hdesk:
            user32.CloseDesktop(hdesk)
        wfp = user32.WindowFromPoint(wintypes.POINT(x, y))
        wfp_root = user32.GetAncestor(wfp, _GA_ROOT) if wfp else 0
        fg_after = _win_window_info(user32, user32.GetForegroundWindow())
        self.last_windows_geometry = {
            "pythonMachine": platform.machine(),
            "sessionId": int(sid.value),
            "inputDesktopOpen": input_desktop_open,
            "targetPid": int(process.pid),
            "hwnd": int(hwnd),
            "hwndCount": len(hwnds),
            "origin": [int(origin.x), int(origin.y)],
            "client": [int(rc.right - rc.left), int(rc.bottom - rc.top)],
            "viewport": [vw, vh],
            "mapped": [x, y],
            "screen": [int(size.width), int(size.height)],
            "foregroundBefore": fg_before,
            "foregroundAfter": fg_after,
            "foregroundMatches": bool(fg_after["hwnd"] == int(hwnd)),
            "windowAtPoint": _win_window_info(user32, wfp),
            "windowAtPointRoot": _win_window_info(user32, wfp_root),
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

    def _perform_windows(self, process: Any, request: dict[str, Any]) -> None:
        action = request.get("action")
        point = self._point(process, request) if action not in {"keys", "text"} else None
        if action == "click":
            if self.down:
                raise ValueError("cannot click while a drag button is held")
            assert point is not None
            self._win_mouse_move(*point)
            time.sleep(0.05)
            self._win_mouse_button(True)
            time.sleep(0.05)
            self._win_mouse_button(False)
            time.sleep(0.08)
        elif action == "double-click":
            if self.down:
                raise ValueError("cannot double-click while a drag button is held")
            assert point is not None
            self._win_mouse_move(*point)
            time.sleep(0.05)
            for _ in range(2):
                self._win_mouse_button(True)
                time.sleep(0.04)
                self._win_mouse_button(False)
                time.sleep(0.06)
        elif action == "down":
            if self.down:
                raise ValueError("left button is already held")
            assert point is not None
            self._win_mouse_move_smooth(*point, duration=0.15)
            time.sleep(0.08)
            self._win_mouse_button(True)
            time.sleep(0.1)
            self.down = True
        elif action == "drag":
            if not self.down:
                raise ValueError("drag requires a held left button")
            assert point is not None and self._win_user32 is not None
            cur = wintypes.POINT()
            self._win_user32.GetCursorPos(ctypes.byref(cur))
            cur_x, cur_y = int(cur.x), int(cur.y)
            dx = point[0] - cur_x
            dy = point[1] - cur_y
            dist = math.hypot(dx, dy)
            if dist > 24:
                nudge_x = round(cur_x + dx * (16.0 / dist))
                nudge_y = round(cur_y + dy * (16.0 / dist))
                self._win_mouse_move_smooth(nudge_x, nudge_y, duration=0.12)
            mid_x = round((cur_x + point[0]) / 2)
            mid_y = round((cur_y + point[1]) / 2)
            self._win_mouse_move_smooth(mid_x, mid_y, duration=0.25)
            self._win_mouse_move_smooth(*point, duration=0.25)
            time.sleep(0.08)
        elif action == "up":
            if not self.down:
                raise ValueError("release requires a held left button")
            assert point is not None
            self._win_mouse_move_smooth(*point, duration=0.12)
            self._win_mouse_button(False)
            self.down = False
            time.sleep(0.08)
        elif action == "scroll":
            clicks = request.get("clicks")
            if self.down or type(clicks) is not int or not 1 <= abs(clicks) <= 8:
                raise ValueError("invalid native scroll request")
            assert point is not None
            self._win_mouse_move(*point)
            inp = _INPUT(type=_INPUT_MOUSE)
            inp.union.mi = _MOUSEINPUT(
                dx=0, dy=0, mouseData=ctypes.c_uint32(clicks * 120).value,
                dwFlags=_MOUSEEVENTF_WHEEL, time=0, dwExtraInfo=0,
            )
            self._win_send_inputs([inp])
        elif action == "keys":
            keys = request.get("keys")
            if not isinstance(keys, list) or not 1 <= len(keys) <= 3 or not all(key in _WIN_VK for key in keys):
                raise ValueError("invalid native key request")
            downs = []
            for key in keys:
                inp = _INPUT(type=_INPUT_KEYBOARD)
                inp.union.ki = _KEYBDINPUT(wVk=_WIN_VK[key], wScan=0, dwFlags=0, time=0, dwExtraInfo=0)
                downs.append(inp)
            ups = []
            for key in reversed(keys):
                inp = _INPUT(type=_INPUT_KEYBOARD)
                inp.union.ki = _KEYBDINPUT(wVk=_WIN_VK[key], wScan=0, dwFlags=_KEYEVENTF_KEYUP, time=0, dwExtraInfo=0)
                ups.append(inp)
            self._win_send_inputs(downs + ups)
            time.sleep(0.08)
        elif action == "text":
            text = request.get("text")
            if not isinstance(text, str) or not 0 < len(text) <= 2048 or any(ord(char) < 32 or ord(char) > 126 for char in text):
                raise ValueError("invalid native text request")
            for ch in text:
                down_inp = _INPUT(type=_INPUT_KEYBOARD)
                down_inp.union.ki = _KEYBDINPUT(wVk=0, wScan=ord(ch), dwFlags=_KEYEVENTF_UNICODE, time=0, dwExtraInfo=0)
                up_inp = _INPUT(type=_INPUT_KEYBOARD)
                up_inp.union.ki = _KEYBDINPUT(wVk=0, wScan=ord(ch), dwFlags=_KEYEVENTF_UNICODE | _KEYEVENTF_KEYUP, time=0, dwExtraInfo=0)
                self._win_send_inputs([down_inp, up_inp])
                time.sleep(0.02)
        else:
            raise ValueError(f"unsupported native input action: {action}")
        if self.last_windows_geometry is not None and self._win_user32 is not None:
            cur = wintypes.POINT()
            if self._win_user32.GetCursorPos(ctypes.byref(cur)):
                self.last_windows_geometry["cursorAfter"] = [int(cur.x), int(cur.y)]
        self.counts[action] = self.counts.get(action, 0) + 1

    def perform(self, process: Any, request: dict[str, Any]) -> None:
        if self.native is not None:
            # The existing adapter validates this exact Popen target and maps
            # viewport points through its actual native window, not WebKit's
            # unsupported outerWidth/outerHeight properties.
            self.native.perform(process, request)
            return
        if os.name == "nt":
            self._perform_windows(process, request)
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
        if os.name == "nt":
            self._win_mouse_button(False)
        else:
            self.ui.mouseUp(button="left")
        self.down = False
        self.counts["owned-release-posts"] = self.counts.get("owned-release-posts", 0) + 1
