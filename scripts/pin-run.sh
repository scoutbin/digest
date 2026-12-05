#!/bin/sh
# The typical digest run that pin.lock describes: log files by path and on
# stdin, as text and as JSON. Run it wrapped by pin, after scripts/build.sh.
#
#   pin enforce scripts/pin-run.sh
set -eu

logs=test/examples/testdata/native
bin/digest "$logs"/*.log
bin/digest --json "$logs"/go-slog-json.log
bin/digest < "$logs"/dotnet-console-crash.log
