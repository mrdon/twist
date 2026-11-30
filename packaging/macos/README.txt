Twist - Trade Wars 2002 terminal client

Install:
  1. Copy "twist" from this disk image to /usr/local/bin, e.g. in Terminal:
       sudo mkdir -p /usr/local/bin
       sudo cp /Volumes/twist/twist /usr/local/bin/
  2. twist isn't notarized, so clear the download quarantine once:
       sudo xattr -d com.apple.quarantine /usr/local/bin/twist

Run:
  twist host[:port]      (port defaults to 23; Ctrl-] quits)

The binary is universal and runs on both Intel and Apple Silicon Macs.
https://github.com/mrdon/twist
