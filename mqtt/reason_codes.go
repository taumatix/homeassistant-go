package mqtt

// The MQTT 5.0 reason codes, maintained by hand: the set is fixed by the
// specification (https://docs.oasis-open.org/mqtt/mqtt/v5.0/mqtt-v5.0.html,
// section 2.4). Code 0 is left out: it means success in several packets under
// different names. The descriptions are not quotations of the specification.
var (
	mqttReasonCodes = map[ReasonCode]MQTTReasonCode{
		ReasonCode(1): {
			ReasonCode: ReasonCode(1),
			Name:       "Granted QoS 1",
			Packets: []string{
				"SUBACK",
			},
			Details: "-",
		},
		ReasonCode(2): {
			ReasonCode: ReasonCode(2),
			Name:       "Granted QoS 2",
			Packets: []string{
				"SUBACK",
			},
			Details: "-",
		},
		ReasonCode(4): {
			ReasonCode: ReasonCode(4),
			Name:       "Disconnect with Will Message",
			Packets: []string{
				"DISCONNECT",
			},
			Details: "Only used for DISCONNECT packets, and it is suitable for situations where the client wants to disconnect normally, but the server still needs to publish a will message. For example, the clients want to be notified of session expiration.",
		},
		ReasonCode(16): {
			ReasonCode: ReasonCode(16),
			Name:       "No matching subscribers",
			Packets: []string{
				"PUBACK",
				"PUBREC",
			},
			Details: "This Reason Code is used to indicate to the sender that the message has been received, but there are currently no matching subscribers, so only the server can use this Reason Code. We can know that no one will receive our message when we receive a response packet with Reason Code 0x10, but we cannot assume that everyone will receive our message when we do not receive a response packet with Reason Code 0x10, unless there will be at most one subscriber. But note that using 0x10 instead of 0x00 when there are no matching subscribers is not a mandatory behavior, it depends on the specific implementation of the server.",
		},
		ReasonCode(17): {
			ReasonCode: ReasonCode(17),
			Name:       "No subscription existed",
			Packets: []string{
				"UNSUBACK",
			},
			Details: "Only used for UNSUBACK packets, indicating that no matching subscription was found when unsubscribing.",
		},
		ReasonCode(24): {
			ReasonCode: ReasonCode(24),
			Name:       "Continue authentication",
			Packets: []string{
				"AUTH",
			},
			Details: "Only used for AUTH packets, indicating to continue authentication. Through this Reason Code, the client and server can exchange AUTH packets any number of times to meet the needs of different authentication methods.",
		},
		ReasonCode(25): {
			ReasonCode: ReasonCode(25),
			Name:       "Re-authenticate",
			Packets: []string{
				"AUTH",
			},
			Details: "Only used for AUTH packets. After enhanced authentication is successful, the client can initiate re-authentication at any time by sending an AUTH packet with Reason Code 0x19. During re-authentication, other packet sending and receiving will continue normally. If re-authentication fails, the connection will be closed.",
		},
		ReasonCode(128): {
			ReasonCode: ReasonCode(128),
			Name:       "Unspecified error",
			Packets: []string{
				"CONNACK",
				"PUBACK",
				"PUBREC",
				"SUBACK",
				"UNSUBACK",
				"DISCONNECT",
			},
			Details: "Indicates an unspecified error. When one party does not wish to disclose the specific cause of the error to the other party, or no Reason Code can match the current situation in the protocol specification, it can use this Reason Code in the packet.",
		},
		ReasonCode(129): {
			ReasonCode: ReasonCode(129),
			Name:       "Malformed Packet",
			Packets: []string{
				"CONNACK",
				"DISCONNECT",
			},
			Details: "Indicates that the received packet cannot be correctly parsed according to the protocol specifications. In MQTT, we refer to these types of packets as malformed packets.",
		},
		ReasonCode(130): {
			ReasonCode: ReasonCode(130),
			Name:       "Protocol Error",
			Packets: []string{
				"CONNACK",
				"DISCONNECT",
			},
			Details: "Protocol errors usually refer to errors that can be discovered only after the control packet is parsed according to the protocol specifications, including data that the protocol does not allow, behavior that does not conform to the protocol requirements, and so on. For example, the client sends two CONNECT packets within a single connection.",
		},
		ReasonCode(131): {
			ReasonCode: ReasonCode(131),
			Name:       "Implementation specific error",
			Packets: []string{
				"CONNACK",
				"PUBACK",
				"PUBREC",
				"SUBACK",
				"UNSUBACK",
				"DISCONNECT",
			},
			Details: "The packet is valid, but not accepted by the current receiver's implementation.",
		},
		ReasonCode(132): {
			ReasonCode: ReasonCode(132),
			Name:       "Unsupported Protocol Version",
			Packets: []string{
				"CONNACK",
			},
			Details: "Only used for CONNACK packets, indicating that the server does not support the MQTT protocol version requested by the client.",
		},
		ReasonCode(133): {
			ReasonCode: ReasonCode(133),
			Name:       "Client Identifier not valid",
			Packets: []string{
				"CONNACK",
			},
			Details: "Only used for CONNACK packets, indicating that the Client ID is valid, but is not accepted by the server. For example, the Client ID exceeds the maximum length allowed by the server.",
		},
		ReasonCode(134): {
			ReasonCode: ReasonCode(134),
			Name:       "Bad User Name or Password",
			Packets: []string{
				"CONNACK",
			},
			Details: "Only used for CONNACK packets, indicating that the client was refused a connection because it used an incorrect username or password.",
		},
		ReasonCode(135): {
			ReasonCode: ReasonCode(135),
			Name:       "Not authorized",
			Packets: []string{
				"CONNACK",
				"PUBACK",
				"PUBREC",
				"SUBACK",
				"UNSUBACK",
				"DISCONNECT",
			},
			Details: "Indicates that the operation is not authorized. For example, the client does not have permission to publish messages to the corresponding topic.",
		},
		ReasonCode(136): {
			ReasonCode: ReasonCode(136),
			Name:       "Server unavailable",
			Packets: []string{
				"CONNACK",
			},
			Details: "Only used for CONNACK packets, indicating to the client that the server is currently unavailable. For example, the current server authentication service is abnormal and cannot accept new clients.",
		},
		ReasonCode(137): {
			ReasonCode: ReasonCode(137),
			Name:       "Server busy",
			Packets: []string{
				"CONNACK",
				"DISCONNECT",
			},
			Details: "Indicates to the client that the server is busy, please try again later.",
		},
		ReasonCode(138): {
			ReasonCode: ReasonCode(138),
			Name:       "Banned",
			Packets: []string{
				"CONNACK",
			},
			Details: "Only used for CONNACK packets, indicating that the client is banned from logging in. For example, the server detects abnormal connection behavior from the client, so it adds the client's Client ID or IP address to the blacklist, or the background administrator manually bans the client. Of course, these usually depend on the specific implementation of the server.",
		},
		ReasonCode(139): {
			ReasonCode: ReasonCode(139),
			Name:       "Server shutting down",
			Packets: []string{
				"DISCONNECT",
			},
			Details: "Only used for DISCONNECT packets, and only the server can use it. If the server is in the process of or about to shut down, it can inform the client that the connection is terminated because the server is shutting down by actively sending a DISCONNECT packet with Reason Code 0x8B. This can help clients avoid continuing to initiate connection requests to this server after the connection is closed.",
		},
		ReasonCode(140): {
			ReasonCode: ReasonCode(140),
			Name:       "Bad authentication method",
			Packets: []string{
				"CONNACK",
				"DISCONNECT",
			},
			Details: "When the server does not support the enhanced authentication method specified by the client, or the client uses a different authentication method than the previous authentication during re-authentication, the server will send a CONNACK or DISCONNECT packet with Reason Code 0x8C.",
		},
		ReasonCode(141): {
			ReasonCode: ReasonCode(141),
			Name:       "Keep Alive timeout",
			Packets: []string{
				"DISCONNECT",
			},
			Details: "Only used for DISCONNECT packets, and only the server can use it. The server closed the connection because it did not receive any packets within 1.5 times the Keep Alive time.",
		},
		ReasonCode(142): {
			ReasonCode: ReasonCode(142),
			Name:       "Session taken over",
			Packets: []string{
				"DISCONNECT",
			},
			Details: "Only used for DISCONNECT packets, and only the server can use it. Another more recent connection using the same Client ID was established, causing the server to close this connection.",
		},
		ReasonCode(143): {
			ReasonCode: ReasonCode(143),
			Name:       "Topic Filter invalid",
			Packets: []string{
				"SUBACK",
				"UNSUBACK",
				"DISCONNECT",
			},
			Details: "The Topic Filter is in the correct format, but is not accepted by the server. For example, the level of Topic Filters exceeds the maximum number allowed by the server.",
		},
		ReasonCode(144): {
			ReasonCode: ReasonCode(144),
			Name:       "Topic Name invalid",
			Packets: []string{
				"PUBACK",
				"PUBREC",
				"DISCONNECT",
			},
			Details: "The Topic Name is in the correct format, but is not accepted by the client or server.",
		},
		ReasonCode(145): {
			ReasonCode: ReasonCode(145),
			Name:       "Packet identifier in use",
			Packets: []string{
				"PUBACK",
				"PUBREC",
				"SUBACK",
				"UNSUBACK",
				"DISCONNECT",
			},
			Details: "The Packet ID in the received packet is in use. This usually means that the session state of the client and server do not match, or that one of them has an incorrect implementation.",
		},
		ReasonCode(146): {
			ReasonCode: ReasonCode(146),
			Name:       "Packet Identifier not found",
			Packets: []string{
				"PUBREL",
				"PUBCOMP",
			},
			Details: "Only used for PUBREL and PUBCOMP packets, indicating that the Packet ID in the received packet is not found. This usually means that the session state of the client and server do not match, or that one of them has an incorrect implementation.",
		},
		ReasonCode(147): {
			ReasonCode: ReasonCode(147),
			Name:       "Receive Maximum exceeded",
			Packets: []string{
				"DISCONNECT",
			},
			Details: "Only used for DISCONNECT packets, indicating that the maximum receive value has been exceeded. MQTT 5.0 adds a flow control mechanism. When connecting, the client and server agree on the number of reliable messages that can be processed simultaneously through the Receive Maximum property (QoS > 0). Therefore, when the number of unconfirmed messages sent by the sender exceeds this limit, the receiver will send a DISCONNECT packet with Reason Code 0x93 and close the network connection.",
		},
		ReasonCode(148): {
			ReasonCode: ReasonCode(148),
			Name:       "Topic Alias invalid",
			Packets: []string{
				"DISCONNECT",
			},
			Details: "Only used for DISCONNECT packets, indicating that the Topic Alias is invalid. If the Topic Alias value in the PUBLISH packet is 0 or greater than the maximum Topic Alias agreed upon at the time of connection, the receiver will consider this a protocol error and send a DISCONNECT packet with Reason Code 0x94 and close the network connection.",
		},
		ReasonCode(149): {
			ReasonCode: ReasonCode(149),
			Name:       "Packet too large",
			Packets: []string{
				"CONNACK",
				"DISCONNECT",
			},
			Details: "The packet exceeds the maximum allowable size agreed upon at the time of connection.",
		},
		ReasonCode(150): {
			ReasonCode: ReasonCode(150),
			Name:       "Message rate too high",
			Packets: []string{
				"DISCONNECT",
			},
			Details: "Only used for DISCONNECT packets, indicating that the message rate is too high. The server may limit the message rate of the client, for example, allowing a maximum of 100 messages per second. When the client exceeds this limit, the server will send a DISCONNECT packet with Reason Code 0x96 and close the network connection.",
		},
		ReasonCode(151): {
			ReasonCode: ReasonCode(151),
			Name:       "Quota exceeded",
			Packets: []string{
				"CONNACK",
				"PUBACK",
				"PUBREC",
				"SUBACK",
				"DISCONNECT",
			},
			Details: "Used to indicate that a quota limit has been exceeded. The server may limit the sending quota of the publisher, such as allowing a maximum of 1000 messages to be forwarded daily. When the publisher exhausts the quota, the server will use this Reason Code in acknowledgment packets such as PUBACK to remind the publisher. On the other hand, the server may also limit the number of connections and subscriptions of the client. When this limit is exceeded, the server will indicate to the client through CONNACK or SUBACK packets that the current quota has been exceeded. Some strict clients and servers may choose to send a DISCONNECT packet and close the connection when they detect that the peer has exceeded the quota.",
		},
		ReasonCode(152): {
			ReasonCode: ReasonCode(152),
			Name:       "Administrative action",
			Packets: []string{
				"DISCONNECT",
			},
			Details: "Only used for DISCONNECT packets, indicating to the client that the connection was closed due to a management operation, such as an administrator kicking out the client connection in the background.",
		},
		ReasonCode(153): {
			ReasonCode: ReasonCode(153),
			Name:       "Payload format invalid",
			Packets: []string{
				"PUBACK",
				"PUBREC",
				"DISCONNECT",
			},
			Details: "Indicates that the format of the Payload does not match the format indicated by the Payload Format Indicator property.",
		},
		ReasonCode(154): {
			ReasonCode: ReasonCode(154),
			Name:       "Retain not supported",
			Packets: []string{
				"CONNACK",
				"DISCONNECT",
			},
			Details: "The server does not support retained messages.",
		},
		ReasonCode(155): {
			ReasonCode: ReasonCode(155),
			Name:       "QoS not supported",
			Packets: []string{
				"CONNACK",
				"DISCONNECT",
			},
			Details: "The server does not support the QoS level requested by the client.",
		},
		ReasonCode(156): {
			ReasonCode: ReasonCode(156),
			Name:       "Use another server",
			Packets: []string{
				"CONNACK",
				"DISCONNECT",
			},
			Details: "The server is temporarily unable to serve the client, and the client should try to connect to another server.",
		},
		ReasonCode(157): {
			ReasonCode: ReasonCode(157),
			Name:       "Server moved",
			Packets: []string{
				"CONNACK",
				"DISCONNECT",
			},
			Details: "The server has moved to another address, and the client should try to connect to the new address.",
		},
		ReasonCode(158): {
			ReasonCode: ReasonCode(158),
			Name:       "Shared Subscriptions not supported",
			Packets: []string{
				"SUBACK",
				"DISCONNECT",
			},
			Details: "The server does not support shared subscriptions.",
		},
		ReasonCode(159): {
			ReasonCode: ReasonCode(159),
			Name:       "Connection rate exceeded",
			Packets: []string{
				"CONNACK",
				"DISCONNECT",
			},
			Details: "The server has exceeded the maximum number of connections it can handle, and the client should try to connect to another server.",
		},
		ReasonCode(160): {
			ReasonCode: ReasonCode(160),
			Name:       "Maximum connect time",
			Packets: []string{
				"DISCONNECT",
			},
			Details: "Only used for DISCONNECT packets, and only the server can use it. For security reasons, the server can limit the maximum connection time of the client for a single authentication. For example, when using JWT authentication, the client connection should not continue after the JWT expires. In this case, the server can send a DISCONNECT packet with Reason Code 0xA0 to indicate to the client that the connection was closed because the maximum allowed connection time has been exceeded. After receiving a DISCONNECT packet with this Reason Code, the client can re-obtain the authentication credentials and request a connection again.",
		},
		ReasonCode(161): {
			ReasonCode: ReasonCode(161),
			Name:       "Subscription Identifiers not supported",
			Packets: []string{
				"SUBACK",
				"DISCONNECT",
			},
			Details: "The server does not support subscription identifiers, but the client's subscription request contains subscription identifiers. The server can either reject the subscription request by sending a SUBACK packet with Reason Code 0xA1, or directly send a DISCONNECT packet with Reason Code 0xA1 and close the network connection.",
		},
		ReasonCode(162): {
			ReasonCode: ReasonCode(162),
			Name:       "Wildcard Subscriptions not supported",
			Packets: []string{
				"SUBACK",
				"DISCONNECT",
			},
			Details: "The server does not support wildcard subscriptions.",
		},
	}
)
