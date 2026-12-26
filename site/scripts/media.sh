#!/bin/sh
# Makes the small videos and first pictures in src/media from ../assets/demos/recordings.
set -eu
cd "$(dirname "$0")/.."
for name in band groceries plant ramen; do
  from="../assets/demos/recordings/$name.mp4"
  ffmpeg -v error -y -i "$from" -map 0:v -c:v libx264 -preset slow -crf 27 -threads 3 -profile:v high -pix_fmt yuv420p -g 60 -movflags +faststart "src/media/$name.mp4" &
  ffmpeg -v error -y -i "$from" -frames:v 1 -q:v 4 "src/media/$name.jpg" &
done
wait
