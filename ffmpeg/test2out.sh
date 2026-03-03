ffmpeg \
    -v quiet \
    -re -f lavfi -i testsrc=size=640x480:rate=30 \
    -c:v libvpx \
    -g 30 \
    -b:v 2M \
    -deadline realtime \
    -cpu-used 5 \
    -f ivf \
    -
