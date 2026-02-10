ffmpeg \
    -f lavfi -i testsrc=duration=5:size=640x480:rate=30 \
    -an \
    -c:v libx264 \
    -b:v 2M \
    -preset medium \
    -bf 0 \
    -tune zerolatency \
    -pix_fmt yuv420p \
    -bsf:v h264_mp4toannexb \
    -f h264 \
    test/output.h264
