FROM gcr.io/distroless/static-debian12:nonroot
COPY piplon /piplon
# The store's directory, owned by nonroot so piplon can write its database
# there. The image has no shell to create it, so it is copied, empty, from
# the base image's nonroot home; a volume mounted on it starts with this
# owner. As the working directory, it is where the default store.path,
# ./piplon.db, lands.
COPY --from=gcr.io/distroless/static-debian12:nonroot --chown=nonroot:nonroot /home/nonroot /var/lib/piplon
WORKDIR /var/lib/piplon
USER nonroot:nonroot
# piplon run serves /metrics, /healthz and /readyz here when serve.listen is
# set to :9464; piplon serve with --listen :9464.
EXPOSE 9464
ENTRYPOINT ["/piplon"]
CMD ["run", "--config", "/etc/piplon/piplon.yaml"]
