FROM ubuntu:26.04
RUN apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends asterisk \
    && rm -rf /var/lib/apt/lists/*
COPY entrypoint.sh /usr/local/bin/nassimhub-sip
RUN chmod 755 /usr/local/bin/nassimhub-sip
ENTRYPOINT ["/usr/local/bin/nassimhub-sip"]
