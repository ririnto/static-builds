# Apache HTTPd packaging rules

Package both `bin/httpd` and `bin/rotatelogs` in the release artifacts selected by [metadata.json](../metadata.json).
Preserve `--enable-static-rotatelogs` in both the [musl](musl.Dockerfile) and [glibc](glibc.Dockerfile) builds.
Keep this option in the [build documentation](README.md#build-options-explicit).
