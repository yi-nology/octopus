FROM golang:1.26.12 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN bash script/build_bots.sh
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/octopusd ./cmd/octopusd
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/octopus-migrate ./cmd/octopus-migrate

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/octopusd /octopusd
COPY --from=build /out/octopus-migrate /octopus-migrate
COPY --from=build /src/plugins/bots /plugins/bots
COPY --from=build /src/etc/config-container.yaml /etc/octopus/config.yaml
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/octopusd", "-config", "/etc/octopus/config.yaml"]