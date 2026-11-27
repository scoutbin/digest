# syntax=docker/dockerfile:1
FROM maven:3.9.16-eclipse-temurin-25@sha256:93b8a14ea2f412782e4e842651273b4d903e35cc496284f178fbbe2d67d00976 AS build
WORKDIR /src
COPY . .
RUN --mount=type=cache,target=/root/.m2 \
    mvn -B -q package dependency:copy-dependencies -DincludeScope=runtime \
 && for module in logback jul log4j2; do \
      mkdir -p /out/$module && cp $module/target/orders-$module-*.jar $module/target/dependency/*.jar /out/$module/; \
    done

FROM eclipse-temurin:25.0.5.1_2-jre@sha256:4ed132f6832e9804b123e89a849a7b4502756ae64a4ee08ebab939d9d5d0a9fa
RUN useradd --system --uid 10001 --no-create-home app
COPY --from=build /out /app
COPY run.sh hosts /app/
USER app
ENTRYPOINT ["/app/run.sh"]
