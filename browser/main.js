function main() {
    document.getElementById("run").onclick = run;
}

async function run() {
    const connection = new RTCPeerConnection({
        iceServers: [{
            urls: "stun:stun.l.google.com:19302"
        }]
    });

    connection.onconnectionstatechange = () => console.log(`conn state: ${connection.connectionState}`);
    connection.oniceconnectionstatechange = () => console.log(`ice state: ${connection.iceConnectionState}`);

    const { promise: onConnected, resolve: onConnectedResolve } = Promise.withResolvers();
    connection.onicecandidate = async (e) => {
        if (e.candidate !== null) {
            return
        }

        const resp = await fetch("http://127.0.0.1:5000/sdp", {
            method: "POST",
            headers: {
                "Content-Type": "application/json"
            },
            body: JSON.stringify({
                conn: crypto.randomUUID(),
                data: connection.localDescription
            })
        });

        if (!resp.ok) {
            throw new Error(`HTTP ${resp.status}`);
        }

        const body = JSON.parse(await resp.text());
        await connection.setRemoteDescription(body.data);

        onConnectedResolve();
    };

    connection.ontrack = (e) => {
        const el = document.createElement(e.track.kind);

        el.srcObject = e.streams[0];
        el.autoplay = true;
        el.controls = true;

        document.getElementById("video").appendChild(el);
    };

    connection.addTransceiver("video", { direction: "recvonly" });

    const sdp = await connection.createOffer();
    await connection.setLocalDescription(sdp);

    await onConnected;
}

if (document.readyState === "complete") {
    main();
} else {
    document.addEventListener("DOMContentLoaded", main);
}
