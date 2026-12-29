#!/usr/bin/python3
"""Possum's settings window.

It only shows what "possum devices --json" reports and runs possum to change
things, so that the window and the command line can't disagree.
"""

import json
import os
import signal
import sys
from pathlib import Path

from PySide6.QtCore import Property, QObject, QProcess, QUrl, Signal, Slot
from PySide6.QtGui import QIcon
from PySide6.QtQml import QQmlApplicationEngine
from PySide6.QtQuickControls2 import QQuickStyle
from PySide6.QtWidgets import QApplication


class Possum(QObject):
    overviewChanged = Signal()
    busyChanged = Signal()
    errorChanged = Signal()

    def __init__(self, command, parent=None):
        super().__init__(parent)
        self._command = command
        self._overview = {}
        self._error = ""
        self._running = 0
        self._refreshing = False
        self._refresh_again = False

    @Property("QVariantMap", notify=overviewChanged)
    def overview(self):
        return self._overview

    @Property(bool, notify=busyChanged)
    def busy(self):
        return self._running > 0

    @Property(str, notify=errorChanged)
    def error(self):
        return self._error

    @Slot()
    def refresh(self):
        # Only one at a time: monitors answer slowly.
        if self._refreshing:
            self._refresh_again = True
            return
        self._refreshing = True
        self._run(["devices", "--json"], self._refreshed)

    @Slot(str, str)
    def set(self, name, value):
        self._change(["set", name, value])

    @Slot(bool)
    def setLights(self, on):
        self._change(["lights", "on" if on else "off"])

    @Slot()
    def sleep(self):
        self._change(["sleep", "--confirm"])

    @Slot()
    def tryOut(self):
        self._change(["sleep", "--for", "30s"])

    @Slot()
    def wake(self):
        self._change(["wake"])

    def _change(self, args):
        self._run(args, self._changed)

    def _changed(self, ok, output, errors):
        # Warnings of a successful command are also visible in the overview.
        self._set_error("" if ok else errors)
        self.refresh()

    def _refreshed(self, ok, output, errors):
        self._refreshing = False
        if not ok:
            self._set_error(errors)
        else:
            overview = json.loads(output)
            # Always notify: a switch that failed to change has to flip back.
            self._overview = overview
            self.overviewChanged.emit()
        if self._refresh_again:
            self._refresh_again = False
            self.refresh()

    def _set_error(self, text):
        text = text.strip().removeprefix("possum: ")
        if text != self._error:
            self._error = text
            self.errorChanged.emit()

    def _run(self, args, done):
        process = QProcess(self)

        def finish(ok):
            output = bytes(process.readAllStandardOutput()).decode()
            errors = bytes(process.readAllStandardError()).decode()
            process.deleteLater()
            self._running -= 1
            self.busyChanged.emit()
            done(ok, output, errors or process.errorString())

        def failed(error):
            # Other errors are followed by the finished signal.
            if error == QProcess.ProcessError.FailedToStart:
                finish(False)

        process.finished.connect(lambda code, _status: finish(code == 0))
        process.errorOccurred.connect(failed)
        self._running += 1
        self.busyChanged.emit()
        process.start(self._command, args)


def create(argv):
    # Let Ctrl+C work when started from a terminal.
    signal.signal(signal.SIGINT, signal.SIG_DFL)
    app = QApplication(argv[:1])
    app.setApplicationName("possum")
    app.setApplicationDisplayName("Possum")
    app.setDesktopFileName("possum-settings")
    app.setWindowIcon(QIcon.fromTheme("possum"))
    if not os.environ.get("QT_QUICK_CONTROLS_STYLE"):
        QQuickStyle.setStyle("org.kde.desktop")
    possum = Possum(argv[1] if len(argv) > 1 else "possum", app)
    engine = QQmlApplicationEngine()
    engine.setInitialProperties({"possum": possum})
    engine.load(QUrl.fromLocalFile(str(Path(__file__).resolve().with_name("Main.qml"))))
    possum.refresh()
    return app, engine


def main():
    app, engine = create(sys.argv)
    if not engine.rootObjects():
        return 1
    code = app.exec()
    # Before the application, or Qt crashes while tearing down the window.
    del engine
    return code


if __name__ == "__main__":
    sys.exit(main())
