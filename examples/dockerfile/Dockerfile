# Any Dockerfile works; this one serves a file with BusyBox's httpd on $PORT.
FROM busybox:1.37
WORKDIR /www
RUN echo "Hello from a Dockerfile" > index.html
CMD ["sh", "-c", "exec httpd -f -p ${PORT:-8080} -h /www"]
