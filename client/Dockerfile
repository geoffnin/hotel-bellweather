# syntax=docker/dockerfile:1

# Builds and tests the Godot client headlessly, the same way locally and in CI:
#   godot   The Godot editor and the Linux export templates.
#   import  The project, with Godot's import cache filled.
#   test    Runs the GUT suites (unit, component, soak) with the real game
#           server; see `make godot-test`. Needs two named build contexts:
#           server (the repository's `docker build --target bin` output)
#           and worlds (the repository's worlds/).
#   export  Exports the Linux build and checks it starts.
#   out     The exported build alone, for
#           `docker build --target out --output build .` (see `make godot`).
#   release A release: the Linux build and the update packs, with
#           CLIENT_VERSION as the build number (see client-release.yml).
#   release-out  Those files alone, for `--output`.
#   play    Runs a scripted session (tools/screenshot.gd) under Xvfb: the
#           scenario and the relay URL are the arguments. With the server
#           and worlds build contexts as for test; the server is used only
#           when $BELLWEATHER_SERVER names it. See tests/networks/.
#
# To move to another Godot release, change GODOT_VERSION and the SHA-512
# values, copied from that release's SHA512-SUMS.txt on GitHub. The macOS and
# Windows editors aren't used here: client-release.yml reads their sums from
# this file to export those builds on GitHub's Mac and Windows runners.

ARG GODOT_VERSION=4.7.2
ARG GODOT_EDITOR_SHA512=9aa00f7a605200940bce3027a567b782f49bd8e940dd06ae9e987bd65aee1b1467edd56ed84fcdcbdd44354bf613bdbb4e5d2913e925850368e150c59ed54c65
ARG GODOT_MACOS_SHA512=38aa16e5bba2083941fc5b3e54be0089bd4cc35e32415f5b9fd9a8a6a7b9818255d44532ea8ef94b5aef56c4b407c2d634fa4f657e4ebe681ebbf59b7bac69ca
ARG GODOT_WINDOWS_SHA512=83decd58fdf67b9d657958a1ae6bf1929c20785315a81effe245874cdc57acb709bf868e00778a96984338c1b29dafdb453c6847747694621c6ecf5da2259993
ARG GODOT_TEMPLATES_SHA512=ca4d71c4d7b81dfc15d1a98baa07534aa95b03fdda78a0075b06672e1648d2e5f40980c9adc28d23e1b92e732ee7bf3461997aa804af74ec2fcd7a93ccb84079

FROM ubuntu:24.04 AS godot
ARG GODOT_VERSION
ARG GODOT_EDITOR_SHA512
ARG GODOT_TEMPLATES_SHA512
RUN apt-get update && \
    apt-get install -y --no-install-recommends ca-certificates curl unzip libfontconfig1 && \
    rm -rf /var/lib/apt/lists/*
# The templates archive holds every platform (about 1.3 GB). Only the Linux
# x86_64 templates are kept, and the archive is deleted in the same layer.
RUN set -eu; \
    base="https://github.com/godotengine/godot/releases/download/${GODOT_VERSION}-stable"; \
    editor="Godot_v${GODOT_VERSION}-stable_linux.x86_64"; \
    templates="/root/.local/share/godot/export_templates/${GODOT_VERSION}.stable"; \
    cd /tmp; \
    curl -fsSL -o editor.zip "$base/$editor.zip"; \
    echo "$GODOT_EDITOR_SHA512  editor.zip" | sha512sum -c -; \
    unzip -q editor.zip; \
    install -m 0755 "$editor" /usr/local/bin/godot; \
    curl -fsSL -o templates.tpz "$base/Godot_v${GODOT_VERSION}-stable_export_templates.tpz"; \
    echo "$GODOT_TEMPLATES_SHA512  templates.tpz" | sha512sum -c -; \
    mkdir -p "$templates"; \
    unzip -q -j templates.tpz \
        templates/version.txt templates/linux_debug.x86_64 templates/linux_release.x86_64 \
        -d "$templates"; \
    rm -rf /tmp/*; \
    godot --headless --version
WORKDIR /project

FROM godot AS import
COPY . .
# --import fills the .godot cache that the tests and the export read. Godot AI
# disables itself in headless mode, apart from its export hook that keeps its
# editor-only autoload out of the build.
RUN godot --headless --import

FROM import AS test
# The real game server and its worlds, laid out as a release bundles them,
# for the tests that play against it (tests/component/test_real_server.gd).
COPY --from=server hotel-server /opt/bells/bellweather-server
COPY --from=worlds . /opt/bells/worlds/
ENV BELLWEATHER_SERVER=/opt/bells/bellweather-server
# GUT exits non-zero when any test fails.
RUN godot --headless -s addons/gut/gut_cmdln.gd -gconfig=res://.gutconfig.json < /dev/null

FROM import AS play
RUN apt-get update && \
    apt-get install -y --no-install-recommends xvfb xauth libgl1 libgl1-mesa-dri libglx-mesa0 \
      libx11-6 libxcursor1 libxext6 libxi6 libxinerama1 libxkbcommon0 libxrandr2 libxrender1 && \
    rm -rf /var/lib/apt/lists/*
COPY --from=server hotel-server /opt/bells/bellweather-server
COPY --from=worlds . /opt/bells/worlds/
# Screenshots and the online code the host writes for the guest go to /out.
ENTRYPOINT ["sh", "-c", "exec timeout 300 xvfb-run -a -s '-screen 0 1280x800x24' godot --path /project --rendering-driver opengl3 --audio-driver Dummy --script res://tools/screenshot.gd -- /out \"$0\" \"$1\" < /dev/null"]

FROM import AS export
RUN mkdir -p build/linux && \
    godot --headless --export-release Linux build/linux/hotel-bellweather.x86_64 && \
    test -x build/linux/hotel-bellweather.x86_64
# Smoke test: the exported build starts and runs the main scene.
# --no-update keeps it off the network.
RUN build/linux/hotel-bellweather.x86_64 --headless --quit-after 10 -- --no-update | tee /tmp/run.log && \
    grep -q " client ready" /tmp/run.log

FROM scratch AS out
COPY --from=export /project/build/ /

FROM import AS release
ARG CLIENT_VERSION=0.0.0
# The build number goes into the executable (application/config/version);
# the packs are what clients download to update in place (see
# docs/client-updates.md). Fonts get their own pack because they rarely
# change and are most of the size.
# Fonts are exported before the build number goes in: every pack carries the
# project settings, and a fonts pack that differed only by build number would
# be downloaded again on every release.
RUN mkdir -p /release/linux && \
    godot --headless --export-pack "Update fonts pack" /release/fonts.pck && \
    sed -i "s/^config\/version=.*/config\/version=\"${CLIENT_VERSION}\"/" project.godot && \
    grep -q "config/version=\"${CLIENT_VERSION}\"" project.godot && \
    godot --headless --export-release Linux /release/linux/hotel-bellweather.x86_64 && \
    godot --headless --export-pack "Update app pack" /release/app.pck && \
    test -s /release/fonts.pck && test -s /release/app.pck && \
    /release/linux/hotel-bellweather.x86_64 --headless --quit-after 10 -- --no-update | tee /tmp/run.log && \
    grep -q " client ready" /tmp/run.log

FROM scratch AS release-out
COPY --from=release /release/ /
