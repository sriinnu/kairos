#!/bin/sh
# Double-click this file to install or update Kairos.
if sh "$(dirname "$0")/setup.sh"; then
  echo
  echo "Done. Go on in the browser. You can close this window."
else
  echo
  echo "Kairos was not installed. The reason is above."
  exit 1
fi
