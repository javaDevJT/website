# syntax=docker/dockerfile:1
# Java and Node are build tools only; the published image contains a jlink runtime.
FROM node:26.15.1-alpine@sha256:5f34ae846dc28d3666d2929d94301a3cf79ca946c36f467525ee869dfb171e33 AS node-toolchain

FROM alpine:3.25.1@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e AS zlib-build
RUN apk add --no-cache alpine-sdk ca-certificates dash=0.5.13.5-r0 && \
    adduser -D builder && addgroup builder abuild && \
    mkdir -p /build/zlib /build/dash /packages /out && chown -R builder:builder /build /packages /out
COPY --chown=builder:builder docker/zlib/APKBUILD /build/zlib/APKBUILD
COPY --chown=builder:builder docker/dash/APKBUILD /build/dash/APKBUILD
USER builder
WORKDIR /build/zlib
ENV XDG_CONFIG_HOME=/home/builder/.config
RUN abuild-keygen -an && install -m 0644 "$XDG_CONFIG_HOME"/abuild/*.rsa.pub /out/
USER root
RUN install -m 0644 /out/*.rsa.pub /etc/apk/keys/
USER builder
# The SDK already contains all build dependencies. Avoid abuild's setuid APK
# installer in the rootless private BuildKit sandbox; keep package checks/tests.
RUN REPODEST=/packages abuild -d && \
    cp /packages/*/*/zlib-*.apk /out/zlib.apk && \
    cd /build/dash && REPODEST=/packages abuild -d && \
    cp /packages/*/*/dash-*.apk /out/dash.apk

FROM eclipse-temurin:25.0.5.1_2-jdk-alpine-3.24@sha256:22edbb1021420ae6e248519d1af07577742314d67d4c60fcbb2e285b7e47fa78 AS jdk
RUN apk add --no-cache libstdc++ libatomic

FROM jdk AS backend-build
COPY --from=node-toolchain /usr/local/ /usr/local/
WORKDIR /app
COPY pom.xml mvnw ./
COPY .mvn ./.mvn
RUN ./mvnw --batch-mode --no-transfer-progress -DskipTests dependency:go-offline

FROM backend-build AS backend-check
ARG QB_SOURCE_COMMIT=unknown
# The native snapshotter copies the parent filesystem for every step. Keep
# source stamping and Maven's npm ci on temporary mounts in one build step.
# Maven writes the verified JAR outside the mounts, under /app/target.
RUN --mount=type=bind,source=src,target=/app/src,rw \
    --mount=type=bind,source=frontend,target=/app/frontend,rw \
    --mount=type=bind,source=scripts/telemetry-runtime-smoke.sh,target=/app/scripts/telemetry-runtime-smoke.sh \
    printf '%s' "$QB_SOURCE_COMMIT" | grep -Eiq '^[[:xdigit:]]{40}$' && \
    mkdir -p src/main/resources/META-INF && \
    printf '%s\n' "$QB_SOURCE_COMMIT" | tr '[:upper:]' '[:lower:]' \
      > src/main/resources/META-INF/website-source-commit && \
    ./mvnw --batch-mode --no-transfer-progress -DfailIfNoTests=true clean verify && \
    sh ./scripts/telemetry-runtime-smoke.sh && \
    cd frontend && npm audit --audit-level=low

FROM jdk AS java-runtime
# jdeps finds static JDK dependencies. Reflection, charset and service-provider
# use in Spring/Hibernate/Netty/PDFBox needs the additional modules below.
RUN --mount=type=bind,from=backend-check,source=/app/target/website-0.0.1-SNAPSHOT.jar,target=/tmp/website.jar \
    --mount=type=bind,source=docker/healthcheck/WebsiteHealthcheck.java,target=/tmp/WebsiteHealthcheck.java \
    mkdir -p /opt/website-healthcheck && \
    javac -d /opt/website-healthcheck /tmp/WebsiteHealthcheck.java && \
    mkdir -p /app/unpacked && cd /app/unpacked && \
    jar -xf /tmp/website.jar && \
    modules="$(jdeps --ignore-missing-deps --multi-release 25 --recursive \
      --print-module-deps --class-path 'BOOT-INF/lib/*' BOOT-INF/classes)" && \
    jlink --add-modules "$modules,java.desktop,java.instrument,java.management,java.naming,java.sql,jdk.charsets,jdk.crypto.ec,jdk.localedata,jdk.unsupported,jdk.zipfs" \
      --strip-debug --no-header-files --no-man-pages --compress=zip-6 \
      --output /opt/java-runtime

FROM alpine:3.25.1@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e AS runtime-base
COPY --from=zlib-build /out/zlib.apk /tmp/zlib.apk
COPY --from=zlib-build /out/dash.apk /tmp/dash.apk
COPY --from=zlib-build /out/*.rsa.pub /etc/apk/keys/
# BuildKit stores snapshots on tmpfs; exported OCI layers preserve this APK DB.
RUN apk --root-tmpfs=no upgrade --no-cache && \
    apk --root-tmpfs=no add --no-cache /tmp/zlib.apk /tmp/dash.apk && rm /tmp/zlib.apk /tmp/dash.apk && \
    apk list --installed zlib | grep -Eq '^zlib-1[.]4-r0[[:space:]]' && \
    test -L /usr/lib/libz.so.1 && test -e /usr/lib/libz.so.1 && \
    apk --root-tmpfs=no add --no-cache ca-certificates-bundle libstdc++ fontconfig font-dejavu && \
    addgroup -g 1001 -S spring && \
    adduser -u 1001 -S spring -G spring && \
    apk --root-tmpfs=no del --no-cache busybox busybox-binsh ssl_client apk-tools

# Copy only the installed runtime tree, including its APK inventory. This keeps
# the package manager and its OpenSSL dependencies out of all published layers.
FROM scratch AS runtime-files
COPY --from=runtime-base / /
ENV JAVA_HOME=/opt/java
ENV PATH="$JAVA_HOME/bin:$PATH" \
    JAVA_OPTS="-Xms256m -Xmx512m -XX:+UseG1GC -XX:MaxGCPauseMillis=200 -Djava.awt.headless=true"
WORKDIR /app
COPY --from=java-runtime /opt/java-runtime /opt/java
COPY --from=java-runtime --chmod=0444 /opt/website-healthcheck/WebsiteHealthcheck.class /app/WebsiteHealthcheck.class
COPY --from=backend-check --chmod=0444 /app/target/website-0.0.1-SNAPSHOT.jar /app/app.jar
USER 1001:1001
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s --start-period=40s --retries=3 \
  CMD ["/opt/java/bin/java", "-Xms8m", "-Xmx32m", "-XX:+UseSerialGC", "-XX:ActiveProcessorCount=1", "-cp", "/app", "WebsiteHealthcheck"]
ENTRYPOINT ["sh", "-c", "exec java $JAVA_OPTS -jar /app/app.jar"]

# Run the packaged app as the production UID to verify the linked Java modules,
# PDF extraction, content parsing, and the actual generated web assets.
FROM runtime-files AS smoke-test
ARG QB_SOURCE_COMMIT=unknown
RUN --network=none --mount=type=bind,from=node-toolchain,source=/bin/busybox,target=/tmp/busybox \
    set -eu; \
    /tmp/busybox mkdir /tmp/website-smoke-tools; \
    /tmp/busybox --install -s /tmp/website-smoke-tools; \
    export PATH="/tmp/website-smoke-tools:$PATH"; \
    fixture_key=/tmp/website-smoke-telemetry.key; \
    app_pid=; \
    cleanup() { if [ -n "$app_pid" ]; then kill "$app_pid" 2>/dev/null || true; wait "$app_pid" 2>/dev/null || true; fi; /tmp/busybox rm -f "$fixture_key"; /tmp/busybox rm -rf /tmp/website-smoke-tools; }; \
    trap cleanup EXIT; \
    test "$(id -u)" = 1001; \
    test ! -e /bin/busybox; \
    test ! -e /usr/bin/ssl_client; \
    test ! -e /usr/bin/curl; \
    test ! -e /usr/lib/libcurl.so.4; \
    test ! -e /sbin/apk; \
    test ! -e /usr/lib/libcrypto.so.3; \
    test ! -e /usr/lib/libssl.so.3; \
    test -s /lib/apk/db/installed; \
    test -s /etc/ssl/certs/ca-certificates.crt; \
    test -s /opt/java/lib/security/cacerts; \
    test -r /app/WebsiteHealthcheck.class; \
    test ! -e /opt/java/bin/javac; \
    umask 077; \
    printf '%s' 'packaged-linked-runtime-smoke-fixture-key' > "$fixture_key"; \
    chmod 0400 "$fixture_key"; \
    test "$(stat -c %a "$fixture_key")" = 400; \
    test "$(stat -c %u "$fixture_key")" = 1001; \
    export OPENWOOF_TELEMETRY_ENABLED=true; \
    export OPENWOOF_INGEST_KEY_FILE="$fixture_key"; \
    expected_source_commit="$(printf '%s' "$QB_SOURCE_COMMIT" | tr '[:upper:]' '[:lower:]')"; \
    case "$expected_source_commit" in \
      b*) stale_source_commit="a${expected_source_commit#?}" ;; \
      *) stale_source_commit="b${expected_source_commit#?}" ;; \
    esac; \
    test "$expected_source_commit" != "$stale_source_commit"; \
    export QB_SOURCE_COMMIT="$stale_source_commit"; \
    java -version; \
    java $JAVA_OPTS -jar /app/app.jar > /tmp/website-smoke.log 2>&1 & \
    app_pid=$!; \
    attempt=0; \
    while [ "$attempt" -lt 60 ]; do \
      if ! kill -0 "$app_pid" 2>/dev/null; then cat /tmp/website-smoke.log; exit 1; fi; \
      if wget -T 5 -qO /tmp/website-health.json http://127.0.0.1:8080/actuator/health; then break; fi; \
      attempt=$((attempt + 1)); \
      sleep 2; \
    done; \
    if [ "$attempt" -ge 60 ]; then cat /tmp/website-smoke.log; exit 1; fi; \
    grep -Eq '"status"[[:space:]]*:[[:space:]]*"UP"' /tmp/website-health.json; \
    grep -Eq "\"sourceCommit\"[[:space:]]*:[[:space:]]*\"$expected_source_commit\"" /tmp/website-health.json; \
    /opt/java/bin/java -Xms8m -Xmx32m -XX:+UseSerialGC -XX:ActiveProcessorCount=1 -cp /app WebsiteHealthcheck; \
    wget -T 5 -qO /tmp/website-client-info.json http://127.0.0.1:8080/api/client/info; \
    grep -Eq '"hostname"[[:space:]]*:[[:space:]]*"javadevjt[.]tech"' /tmp/website-client-info.json; \
    grep -Eq '"username"[[:space:]]*:[[:space:]]*"visitor"' /tmp/website-client-info.json; \
    wget -T 5 -qO /tmp/website-portfolio.json http://127.0.0.1:8080/api/content/portfolio/list; \
    grep -q 'Discord Option Tailer' /tmp/website-portfolio.json; \
    grep -q 'Embedify' /tmp/website-portfolio.json; \
    wget -T 5 -qO /tmp/website-resume.json http://127.0.0.1:8080/api/content/resume; \
    grep -q 'Senior Software Engineer' /tmp/website-resume.json; \
    wget -T 5 -qO /tmp/website-index.html http://127.0.0.1:8080/; \
    js_asset="$(grep -oE 'src="/assets/[^"]+[.]js"' /tmp/website-index.html | head -n 1 | cut -d '"' -f 2)"; \
    css_asset="$(grep -oE 'href="/assets/[^"]+[.]css"' /tmp/website-index.html | head -n 1 | cut -d '"' -f 2)"; \
    test -n "$js_asset" && test -n "$css_asset"; \
    wget -T 5 -qO /tmp/website-app.js "http://127.0.0.1:8080$js_asset"; \
    wget -T 5 -qO /tmp/website-app.css "http://127.0.0.1:8080$css_asset"; \
    test -s /tmp/website-app.js && test -s /tmp/website-app.css

# Scan the runtime filesystem, including OS packages and nested Java libraries.
# CI always reruns this stage against fresh vulnerability data.
FROM aquasec/trivy:0.77.0@sha256:6c905f47039ccead7e05e9c452b9a880e02d5a410d7eb6b70fa71fd9f7f54a36 AS security-scan
RUN --mount=type=bind,from=smoke-test,source=/,target=/scan-root \
    set -eu; \
    scan_cache="$(mktemp -d)"; \
    trap 'rm -rf "$scan_cache"' EXIT; \
    TMPDIR="$scan_cache" trivy --cache-dir "$scan_cache" rootfs \
      --scanners vuln --exit-code 1 --timeout 10m /scan-root; \
    touch /scan-passed

# Default builds publish only the application and linked runtime.
FROM runtime-files AS runtime
ARG QB_SOURCE_COMMIT=unknown
ENV QB_SOURCE_COMMIT=${QB_SOURCE_COMMIT}
# This read-only build mount forces publication to depend on a scan of this
# exact runtime filesystem without shipping the scanner or scan files.
RUN --mount=type=bind,from=security-scan,source=/scan-passed,target=/scan-passed \
    test -f /scan-passed
