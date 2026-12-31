# The JDBC bridge. It holds no drivers: put the ones you need into the folder that is mounted at /drivers.
FROM --platform=$BUILDPLATFORM eclipse-temurin:21-jdk-alpine@sha256:c07bb82e004a166b5d3d63b84ad70e2e822f228505e2e0c0b8dfdc2890d22f13 AS build
WORKDIR /src
COPY Bridge.java .
RUN javac -Xlint:all -Werror -d /out Bridge.java

# Some drivers bring compiled code that Alpine cannot run.
FROM eclipse-temurin:21-jre-noble@sha256:24993b031606539deb2743c4623a63285995177fcabbf8f99378a241dddab5f7
COPY --from=build /out /app
RUN useradd -u 10001 bridge && mkdir -p /drivers /config /data && chown bridge /data
USER 10001
EXPOSE 8095
HEALTHCHECK --interval=10s --timeout=3s CMD wget -q -O /dev/null http://127.0.0.1:8095/healthz || exit 1
# Apache Ignite's driver reaches into this part of Java.
ENTRYPOINT ["java", "-XX:MaxRAMPercentage=70", "--add-opens=java.base/java.nio=ALL-UNNAMED", "-cp", "/app", "Bridge"]
