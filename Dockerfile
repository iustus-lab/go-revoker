FROM golang:1.25-alpine3.22

RUN mkdir /revoker
WORKDIR /revoker
COPY . .

RUN GOPROXY=https://goproxy.io go get -d -v ./...
RUN go build .

EXPOSE 8080

CMD "./revoker"
