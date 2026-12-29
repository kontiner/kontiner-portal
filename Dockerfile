# This only packs bin/portal-ARCH, which make image and make images build.
FROM gcr.io/distroless/static-debian12:nonroot
ARG TARGETARCH
COPY bin/portal-${TARGETARCH} /portal
# The volume mounts here: a new one takes the owner of this directory, which
# is the user nonroot of this image.
ENV PORTAL_DATA=/home/nonroot
EXPOSE 8080
ENTRYPOINT ["/portal"]
