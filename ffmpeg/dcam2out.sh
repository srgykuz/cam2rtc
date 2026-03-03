gphoto2 --stdout --capture-movie | ffmpeg -an -i - -s 640x480 -c:v libvpx -g 30 -b:v 2M -deadline realtime -cpu-used 5 -f ivf -
