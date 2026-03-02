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

    document.getElementById("connecting").style.display = "block";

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

    const { promise: onicedone, resolve: onicedoneresolve } = Promise.withResolvers();
    const { promise: onconnected, resolve: onconnectedresolve } = Promise.withResolvers();

    onicedone.then(async () => {
        const id = Math.random().toString(16).slice(2);
        const resp = await fetch(`http://${address}/sdp`, {
            method: "POST",
            headers: {
                "Content-Type": "application/json"
            },
            body: JSON.stringify({
                conn: id,
                data: connection.localDescription
            })
        });

        if (!resp.ok) {
            throw new Error(`HTTP ${resp.status}`);
        }

        const body = JSON.parse(await resp.text());
        await connection.setRemoteDescription(body.data);

        onconnectedresolve();
    });
    onconnected.then(() => {
        document.getElementById("connecting").style.display = "none";
    });

    connection.onicecandidate = (e) => {
        if (e.candidate === null) {
            onicedoneresolve();
        }
    };
    setTimeout(onicedoneresolve, 3 * 1000);

    if (send) {
        connection.addTransceiver("video", { direction: "sendonly" });

        const stream = await navigator.mediaDevices.getUserMedia({ video: true });
        stream.getTracks().forEach((track) => connection.addTrack(track, stream));

        onconnected.then(() => {
            appendStream(stream);
        });
    }

    if (receive) {
        connection.addTransceiver("video", { direction: "recvonly" });
        connection.ontrack = (e) => {
            appendStream(e.streams[0]);
        };
    }

    const sdp = await connection.createOffer();
    await connection.setLocalDescription(sdp);
}

async function disconnect() {
    if (connection === null) {
        throw new Error("Not connected");
    }

    connection.close();
    connection = null;

    document.getElementById("video").innerHTML = "";
}

function appendStream(stream) {
    const el = document.createElement("video");

    el.srcObject = stream;
    el.autoplay = true;
    el.controls = true;

    document.getElementById("video").appendChild(el);
}

if (document.readyState === "complete") {
    main();
} else {
    document.addEventListener("DOMContentLoaded", main);
}
