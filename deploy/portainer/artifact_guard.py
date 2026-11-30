#!/usr/bin/env python3
"""Separate guard namespace for the explicitly authorized old-VPS image copy."""
import importlib.util
from pathlib import Path

file = Path(__file__).with_name('cpu_guard.py')
spec = importlib.util.spec_from_file_location('artifact_cpu_guard', file)
guard = importlib.util.module_from_spec(spec)
spec.loader.exec_module(guard)
guard.SLICE = 'clarinartifacts.slice'
guard.MONITOR = 'clarinartifacts-monitor.service'
guard.WATCHDOG = 'clarinartifacts-watchdog.service'
# Child services must relaunch this namespace wrapper, rather than the default.
guard.__file__ = str(Path(__file__).resolve())
raise SystemExit(guard.main())
