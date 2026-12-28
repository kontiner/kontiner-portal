# make image builds bin/portal first, so this only packs it.
FROM gcr.io/distroless/static-debian12:nonroot
COPY bin/portal /portal
# The volume mounts here: a new one takes the owner of this directory, which
# is the user nonroot of this image.
ENV PORTAL_DATA=/home/nonroot
EXPOSE 8080
ENTRYPOINT ["/portal"]
