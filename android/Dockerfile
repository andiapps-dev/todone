# Fully self-contained Android build toolchain — nothing Android-specific
# needs to be installed on the host. Builds on top of the official Gradle
# image (JDK + Gradle already present) and layers the Android SDK
# command-line tools on top.
#
# If the cmdline-tools download URL below 404s, grab the current one from
# https://developer.android.com/studio#command-line-tools-only (Linux) and
# swap it in — Google rotates the build number periodically.
FROM gradle:8.9-jdk17

ENV ANDROID_SDK_ROOT=/opt/android-sdk \
    ANDROID_HOME=/opt/android-sdk \
    PATH="/opt/android-sdk/cmdline-tools/latest/bin:/opt/android-sdk/platform-tools:${PATH}"

USER root

RUN apt-get update \
    && apt-get install -y --no-install-recommends curl unzip \
    && rm -rf /var/lib/apt/lists/*

RUN mkdir -p "${ANDROID_SDK_ROOT}/cmdline-tools" \
    && cd "${ANDROID_SDK_ROOT}/cmdline-tools" \
    && curl -fsSL -o cmdline-tools.zip \
         "https://dl.google.com/android/repository/commandlinetools-linux-11076708_latest.zip" \
    && unzip -q cmdline-tools.zip \
    && rm cmdline-tools.zip \
    && mv cmdline-tools latest

RUN yes | sdkmanager --licenses >/dev/null 2>&1 || true \
    && sdkmanager --update >/dev/null \
    && sdkmanager --install \
         "platform-tools" \
         "platforms;android-37.0" \
         "build-tools;36.0.0" \
       >/dev/null

# Readable/executable by any UID — the actual run-time user is whatever
# UID/GID build.sh passes via `docker run --user`, matching the host user
# that owns the bind-mounted /workspace, not a UID baked in here (the host
# account's UID isn't the usual 1000, so hardcoding one would just trade
# one permission mismatch for another).
RUN chmod -R a+rX "${ANDROID_SDK_ROOT}"

WORKDIR /workspace
