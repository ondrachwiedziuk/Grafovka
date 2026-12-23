FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /grafovka .

FROM scratch
COPY --from=build /grafovka /grafovka
# config.json, game.json and rules.md are here
WORKDIR /data
ENTRYPOINT ["/grafovka"]
