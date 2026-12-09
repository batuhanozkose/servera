FROM eclipse-temurin:21-jdk-alpine
WORKDIR /app
RUN mkdir lib && cd lib && for u in \
      org/postgresql/postgresql/42.7.7/postgresql-42.7.7.jar \
      com/mysql/mysql-connector-j/9.4.0/mysql-connector-j-9.4.0.jar \
      com/zaxxer/HikariCP/6.3.0/HikariCP-6.3.0.jar \
      org/slf4j/slf4j-api/2.0.17/slf4j-api-2.0.17.jar \
      org/slf4j/slf4j-nop/2.0.17/slf4j-nop-2.0.17.jar \
      redis/clients/jedis/6.0.0/jedis-6.0.0.jar \
      org/apache/commons/commons-pool2/2.12.1/commons-pool2-2.12.1.jar \
      org/json/json/20250107/json-20250107.jar \
      com/google/code/gson/gson/2.13.1/gson-2.13.1.jar; do \
      wget -q "https://repo1.maven.org/maven2/$u"; done
COPY Main.java .
RUN javac -cp 'lib/*' -d . Main.java
CMD ["java", "-cp", "lib/*:.", "Main"]
