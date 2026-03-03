# adb push scrcpy-server-v3.3.4 /data/local/tmp/scrcpy-server-manual.jar
adb forward tcp:1234 localabstract:scrcpy
adb shell CLASSPATH=/data/local/tmp/scrcpy-server-manual.jar app_process / com.genymobile.scrcpy.Server 3.3.4 tunnel_forward=true audio=false control=false cleanup=false raw_stream=true video_source=camera max_size=1024 video_bit_rate=1000000 video_codec=h264 capture_orientation=90 camera_fps=30 &
ffmpeg -i tcp://localhost:1234 -c:v libvpx -g 30 -b:v 1M -deadline realtime -cpu-used 5 -f ivf -
