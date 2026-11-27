#!/bin/sh
set -eu
exec 2>&1

case "${1:-}" in
  spring-boot) exec java -cp '/app/logback/*' orders.spring.OrdersApplication ;;
  spring-logstash) exec java -cp '/app/logback/*' orders.spring.OrdersApplication --logging.structured.format.console=logstash ;;
  spring-ecs) exec java -cp '/app/logback/*' orders.spring.OrdersApplication --logging.structured.format.console=ecs ;;
  custom) exec java -Dlogback.configurationFile=custom-logback.xml -cp '/app/logback/*' orders.custom.CustomMain ;;
  jul) exec java -cp '/app/jul/*' orders.jul.JulMain ;;
  java-crash) exec java -cp '/app/jul/*' orders.jul.CrashMain ;;
  log4j2) exec java -Djdk.net.hosts.file=/app/hosts -cp '/app/log4j2/*' orders.log4j2.Log4j2Main ;;
  *) echo "usage: run.sh <stack>" >&2; exit 64 ;;
esac
