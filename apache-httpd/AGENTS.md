# Apache HTTPd packaging rules

Package both `bin/httpd` and `bin/rotatelogs` in the release artifacts selected by [metadata.json](../metadata.json).
Preserve `--enable-static-rotatelogs` in [Dockerfile](musl.Dockerfile) and its documented [build option](README.md#build-options-explicit).
