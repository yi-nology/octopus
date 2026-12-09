FROM node:22-slim AS frontend
RUN npm i -g pnpm@11
WORKDIR /fe
COPY frontend/package.json frontend/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY frontend/ .
RUN pnpm build

FROM golang:1.27.4 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=frontend /web/dist ./web/dist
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