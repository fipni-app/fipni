# Fipni in a container, for Docker and Podman. The guide is docs/docker.md.
#
#   docker build -t ghcr.io/fipni-app/fipni .

# First, build the program. This part runs on the computer's own kind of
# processor, whichever one the image is for: Go builds for the others by itself.
# "1.26" is the newest Go 1.26 there is, for its security fixes.
FROM --platform=$BUILDPLATFORM docker.io/library/golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
# .dockerignore says what this is: the source, and nothing else in the folder.
COPY . .
ARG TARGETOS TARGETARCH
# The version that "fipni version" shows; a build without one says "dev".
ARG VERSION
# timetzdata puts the world's time zones in the program, so that TZ works in an
# image that has nothing else.
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -tags timetzdata \
	-ldflags "-s -w -X github.com/fipni-app/fipni/internal/cli.version=$VERSION" -o /fipni ./cmd/fipni
RUN mkdir /empty

# The image itself starts from nothing: no shell and no other programs, so there
# is nothing else to keep up to date.
FROM scratch
LABEL org.opencontainers.image.source="https://github.com/fipni-app/fipni" \
	org.opencontainers.image.licenses="AGPL-3.0-or-later"
COPY LICENSE NOTICES /
# The program belongs to the administrator, so Fipni cannot change it.
COPY --from=build /fipni /usr/local/bin/fipni
# A new volume takes over the owner of the folder it is put on: Fipni's user.
COPY --from=build --chown=65532:65532 /empty /data
# Fipni's own user. Not 1000: that is often the person's own account outside the
# container, where the agents run too.
USER 65532:65532
# The data is one folder down, because the backups go next to it: this way both
# are on the volume. SQLite puts its temporary files in the folder that Fipni runs
# in, as there is no /tmp.
ENV FIPNI_DATA=/data/fipni
WORKDIR /data
VOLUME /data
# Only the encrypted address. Nothing outside the container reaches the other one.
EXPOSE 8766
ENTRYPOINT ["/usr/local/bin/fipni"]
CMD ["serve"]
