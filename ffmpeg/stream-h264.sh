ffmpeg \
    -v quiet \
    -re -f lavfi -i testsrc=size=640x480:rate=30 \
    -c:v libx264 \
    -tune zerolatency \
    -bf 0 \
    -pix_fmt yuv420p \
    -f h264 \
    -
