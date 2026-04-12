#!/bin/bash
set -e

# Generate go2rtc config from session.json baby UIDs
SESSION_FILE="${NANIT_SESSION_FILE:-/data/session.json}"
GO2RTC_CONFIG="/data/go2rtc.yaml"

if [ -f "$SESSION_FILE" ] && [ "${NANIT_RTSP_ENABLED:-true}" = "true" ]; then
    echo "Generating go2rtc config from session..."

    # Build streams config from baby UIDs and names
    echo "streams:" > "$GO2RTC_CONFIG"
    jq -r '.babies[] | "\(.uid) \(.name // .uid)"' "$SESSION_FILE" 2>/dev/null | while read -r uid name; do
        # Sanitize name for use as stream key (lowercase, replace spaces with hyphens)
        key=$(echo "$name" | tr '[:upper:]' '[:lower:]' | tr ' ' '-' | tr -cd 'a-z0-9-')
        echo "  ${key}:" >> "$GO2RTC_CONFIG"
        echo "    - rtmp://127.0.0.1:1935/local/${uid}" >> "$GO2RTC_CONFIG"
    done

    # RTSP listener
    echo "" >> "$GO2RTC_CONFIG"
    echo "rtsp:" >> "$GO2RTC_CONFIG"
    echo "  listen: \":8554\"" >> "$GO2RTC_CONFIG"

    # API listener (needed for ONVIF and health checks)
    echo "" >> "$GO2RTC_CONFIG"
    echo "api:" >> "$GO2RTC_CONFIG"
    echo "  listen: \":1984\"" >> "$GO2RTC_CONFIG"

    cat "$GO2RTC_CONFIG"

    # Start go2rtc in background
    echo "Starting go2rtc..."
    /app/bin/go2rtc -config "$GO2RTC_CONFIG" &
    GO2RTC_PID=$!
else
    echo "RTSP disabled or no session file, skipping go2rtc"
fi

# Start nanit as main process
echo "Starting nanit..."
/app/bin/nanit &
NANIT_PID=$!

# Handle signals — forward to both processes
trap 'kill $NANIT_PID $GO2RTC_PID 2>/dev/null; exit 0' SIGTERM SIGINT

# Wait for either to exit
wait -n $NANIT_PID ${GO2RTC_PID:-} 2>/dev/null
EXIT_CODE=$?

echo "Process exited with code $EXIT_CODE, shutting down..."
kill $NANIT_PID $GO2RTC_PID 2>/dev/null
wait
exit $EXIT_CODE
