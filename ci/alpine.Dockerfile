ARG ALPINE=alpine:3.25.1

FROM $ALPINE

RUN apk --no-cache --no-progress add tzdata ca-certificates

ARG TARGETPLATFORM
COPY $TARGETPLATFORM/turna /
ENTRYPOINT [ "/turna" ]
