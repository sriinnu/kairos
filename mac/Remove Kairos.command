#!/bin/sh
# Double-click this file to remove the Kairos program. Your hours stay.
cd "$(dirname "$0")" || exit 1
[ -e installed.txt ] || { echo "This isn't an installed Kairos."; exit 1; }
# Everything that removes something in Kairos asks twice.
for question in "Remove the Kairos program from this Mac? Your hours stay." "Really remove it?"; do
  printf '%s Type yes: ' "$question"
  read -r answer
  [ "$answer" = yes ] || { echo "Nothing was removed."; exit 0; }
done
./kairos browser uninstall || exit 1
rm -rf extension
rm -f kairos installed.txt "Remove Kairos.command"
cd .. && rmdir Kairos 2>/dev/null
echo "Kairos is removed. Remove its card in chrome://extensions too."
echo "Your hours are still on this Mac. If you install Kairos again, they are back."
