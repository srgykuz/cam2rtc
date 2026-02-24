/**
 * @type {RTCPeerConnection}
 */
let connection = null;

function main() {
    document.getElementById("connect").onclick = connect;
    document.getElementById("disconnect").onclick = disconnect;
}

async function connect() {
    if (connection !== null) {
        throw new Error("Already connected");
    }

    const address = document.getElementById("form-address").value;
    const send = document.getElementById("form-send").checked;
    const receive = document.getElementById("form-receive").checked;

    connection = new RTCPeerConnection({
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

        const resp = await fetch(`http://${address}/sdp`, {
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

    if (receive) {
        connection.addTransceiver("video", { direction: "recvonly" });
        connection.ontrack = (e) => {
            const el = document.createElement(e.track.kind);

            el.srcObject = e.streams[0];
            el.autoplay = true;
            el.controls = true;

            document.getElementById("video").appendChild(el);
        };
    }

    const sdp = await connection.createOffer();
    await connection.setLocalDescription(sdp);

    await onConnected;
}

async function disconnect() {
    if (connection === null) {
        throw new Error("Not connected");
    }

    connection.close();
    connection = null;

    document.getElementById("video").childNodes.forEach((el) => el.remove());
}

if (document.readyState === "complete") {
    main();
} else {
    document.addEventListener("DOMContentLoaded", main);
}
