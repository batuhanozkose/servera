FROM python:3.13-alpine
WORKDIR /app
RUN pip install --no-cache-dir --quiet "psycopg[binary]==3.*" "psycopg-pool==3.*" "redis==6.*" "sqlalchemy==2.*" "pymysql==1.*"
COPY main.py .
CMD ["python", "-u", "main.py"]
