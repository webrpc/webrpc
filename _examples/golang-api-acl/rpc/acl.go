package rpc

import "github.com/webrpc/webrpc/_examples/golang-api-acl/proto"

// SECURITY NOTE: order matters — SessionType values form the privilege
// hierarchy (Public < User < Admin) and each value is its bit index in ACL.
const (
	SessionType_Public = proto.SessionTypePublic
	SessionType_User   = proto.SessionTypeUser
	SessionType_Admin  = proto.SessionTypeAdmin
)

// rpcMethodACL maps service -> method -> allowed session types.
// Every method in proto.WebRPCServices must appear here (enforced by Verify at
// startup and in TestACLVerify). Methods missing from this table are denied.
var rpcMethodACL = Config[ACL]{
	"Store": {
		"Ping":         NewACL(SessionType_Public, SessionType_User, SessionType_Admin),
		"ListProducts": NewACL(SessionType_Public, SessionType_User, SessionType_Admin),
		"GetProfile":   NewACL(SessionType_User, SessionType_Admin),
		"PlaceOrder":   NewACL(SessionType_User),
		"ListOrders":   NewACL(SessionType_User, SessionType_Admin),
	},
	"Admin": {
		"ListUsers": NewACL(SessionType_Admin),
		"BanUser":   NewACL(SessionType_Admin),
	},
}
