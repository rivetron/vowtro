# The JDBC bridge. It holds no drivers: put the ones you need into the folder that is mounted at /drivers.
FROM --platform=$BUILDPLATFORM eclipse-temurin:25-jdk-alpine@sha256:22edbb1021420ae6e248519d1af07577742314d67d4c60fcbb2e285b7e47fa78 AS build
WORKDIR /src
COPY Bridge.java .
RUN javac -Xlint:all -Werror -d /out Bridge.java

# Some drivers bring compiled code that Alpine cannot run.
FROM eclipse-temurin:25-jre-noble@sha256:e1f573688f5faf6da5726c0edc3a52bfd8b160f512532ba3aa5a37a79d5c9ffb
COPY --from=build /out /app
RUN useradd -u 10001 bridge && mkdir -p /drivers /config /data && chown bridge /data
USER 10001
EXPOSE 8095
HEALTHCHECK --interval=10s --timeout=3s CMD wget -q -O /dev/null http://127.0.0.1:8095/healthz || exit 1
# Apache Ignite's driver reaches into this part of Java.
ENTRYPOINT ["java", "-XX:MaxRAMPercentage=70", "--add-opens=java.base/java.nio=ALL-UNNAMED", "-cp", "/app", "Bridge"]
