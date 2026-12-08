# ZArchive Go compatibility patch

Derived from Xpl0itU/zarchive-go commit b10800417fcfb095f3ad3bf695b380c4dd967ce8, under its included license.

The original Go implementation serialized names as NUL-terminated strings, while Exzap/ZArchive (the version pinned by Fractal) expects a length prefix followed by name bytes. This patch changes both writer and reader to that representation and removes the leading dummy byte. It rejects names longer than 127 bytes when writing: the pinned native reader's extended-length decoding appears to use the first byte twice, so longer names require separate compatibility testing. Previously exported archives must be regenerated from their original backups. The independent native C++ extraction test remains a mandatory CI gate.
