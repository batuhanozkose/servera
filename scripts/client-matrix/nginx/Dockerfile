FROM nginx:1.29-alpine
COPY nginx.conf.template /etc/nginx/nginx.conf.template
CMD ["sh", "-c", "envsubst '${PG_HOST} ${REDIS_HOST} ${MYSQL_HOST} ${MARIADB_HOST}' < /etc/nginx/nginx.conf.template > /etc/nginx/nginx.conf && exec nginx -g 'daemon off;'"]
