FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod main.go ./
RUN go get github.com/jackc/pgx/v5@v5 github.com/redis/go-redis/v9@v9 github.com/go-sql-driver/mysql@v1 >/dev/null 2>&1 && go mod tidy >/dev/null 2>&1 && go build -o /cm .
FROM alpine:3.22
COPY --from=build /cm /cm
CMD ["/cm"]
