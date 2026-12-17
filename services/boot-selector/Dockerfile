FROM golang:1.27-alpine AS build
WORKDIR /src
COPY main.go wol.go .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /boot-selector main.go wol.go

FROM scratch
COPY --from=build /boot-selector /boot-selector
USER 1000:1000
ENTRYPOINT ["/boot-selector"]
