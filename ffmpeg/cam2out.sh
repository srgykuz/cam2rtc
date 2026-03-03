ffmpeg -an -f v4l2 -i /dev/video0 -s 640x480 -c:v libvpx -g 30 -b:v 2M -deadline realtime -cpu-used 5 -f ivf -
