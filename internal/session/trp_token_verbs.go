package session

import (
	"bytes"
	"encoding/json"
	"strings"
	"sync"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

type tokenParam uint8

const (
	tokInert tokenParam = iota + 1
	tokSession
	tokSessionID
	tokPane
	tokRefused
)

const tokenVerbSpec = `hello:client=I,version=I,protocol=I,term=I,color_term=I
list-verbs:verb=I
list-keys:
trp-pin:
unsubscribe:
session-info:session=S
list-windows:session=S,rail=I,foreground=I
get-window:session=S,window=P
list-workspaces:session=S
layout-tree:session=S,workspace=I
capture-pane:session=S,window=P,source=I,styled=I,scrollback=I,ansi=I,resolved=I,palette=I,lines=I,commands=I,start=I,end=I,unwrap=I,trim=I
get-agent-state:session=S,window=P
crew-map:session=S,all_sessions=X,watch=I
list-agents:session=S,all=I,all_sessions=X,select=X
agent-activity:session=S,window=P,since=I,since_seq=I,limit=I,recap=I
pane-history:session=S,window=P,before=I,count=I
peek-prompt:session=S,window=P
read-agent:session=S,window=P,list=I,turn=I,earlier=I,answer_to=I,wait=I,timeout=I
explain-agent-screen:session=S,window=P,harness=I,lines=I
command-history:session=S,window=P,limit=I,query=I
get-note:session=S,window=P
read-agent-messages:session=S,to=P,unread=I,notices=I,peek=I,thread=I,limit=I,archive=I
subscribe:session=S,window=P,types=I,queue=I,after_seq=I,boot_id=I,hosts=X,steady_titles=I
stream-pane:session=S,session_id=D,window=P,from_seq=I,boot_id=I,lease_cols=I,lease_rows=I,fit=I,yield=I,repaint_on_resize=I,row_ids=I,images=I,cell_width=I,cell_height=I,viewer=I
report-viewer:session=S,window=P,viewer=I
wait-for:condition=I,session=S,window=P,any_session=X,pattern=I,source=I,new=I,idle=I,until=I,thread=I,command_seq=I,command_id=I,timeout=I,select=X,under=X,every=I,name=X,pid=X,path=X,conditions=X,after=X
list-tasks:session=S,stage=I,holder=P,open=I,project=X,hosts=X,all_sessions=X
get-task:session=S,id=I
send-text:session=S,window=P,text=I,paste=I,submit=I,wait=I,allow_blocked=I,expect=I
send-keys:session=S,window=P,keys=I,literal=I,raw=I,repeat=I,allow_blocked=I,expect=I
steer-agent:session=S,window=P,text=I,queued_id=X,human_nonce=X,expect=I
stop-turn:session=S,window=P
queue-prompt:replace_id=X,original=X,check_images=I,session=S,window=P,text=I,parts=I,human_nonce=I,from=P,client_id=I,expect=I,host=X
ask-agent:session=S,window=P,from=P,from_host=X,text=I,ready_timeout=I,settle=I,timeout=I,lines=I,force=I,allow_blocked=I,stall_timeout=I,select=X,confirm=X,until=I
run:session=S,window=P,command=I,args=I,timeout=I,lines=I
respond:session=S,window=P,action=I,value=I,prompt_id=I,human_nonce=I,timeout=I,risk_ack=I,expect=I
clear-history:session=S,window=P,screen=I
set-note:session=S,window=P,note=I
cancel-queued:session=S,window=P,id=I,all=I,if_no_question=I,expect=I,human_nonce=I,host=X
send-agent-message:delivery_id=X,session=S,to=P,from=P,from_host=X,subject=I,text=I,parts=I,reply_to=I,attachments=X,human_nonce=I,host=X,select=X,confirm=X`

var (
	tokenVerbParamsOnce sync.Once
	tokenVerbParamsMap  map[string]map[string]tokenParam
)

func tokenVerbParams() map[string]map[string]tokenParam {
	tokenVerbParamsOnce.Do(func() {
		m := make(map[string]map[string]tokenParam, 40)
		for rem := tokenVerbSpec; ; {
			line, nextRem, more := strings.Cut(rem, "\n")
			verb, rest, ok := strings.Cut(line, ":")
			if ok {
				roles := map[string]tokenParam{}
				if rest != "" {
					for itemRem := rest; ; {
						item, nextItem, moreItems := strings.Cut(itemRem, ",")
						k, code, ok := strings.Cut(item, "=")
						if ok && len(code) == 1 {
							var role tokenParam
							switch code[0] {
							case 'I':
								role = tokInert
							case 'S':
								role = tokSession
							case 'D':
								role = tokSessionID
							case 'P':
								role = tokPane
							case 'X':
								role = tokRefused
							}
							roles[k] = role
						}
						if !moreItems {
							break
						}
						itemRem = nextItem
					}
				}
				m[verb] = roles
			}
			if !more {
				break
			}
			rem = nextRem
		}
		tokenVerbParamsMap = m
	})
	return tokenVerbParamsMap
}

func (d *Daemon) holdTokenParams(verb string, pa *paneAuth, params json.RawMessage) *verbError {
	deny := func(why string) *verbError { return d.grantForbidden(verb, pa, why) }
	roles, ok := tokenVerbParams()[verb]
	if !ok {
		return deny("an agent token without the admin grant cannot call " + verb)
	}
	var m map[string]json.RawMessage
	if len(bytes.TrimSpace(params)) > 0 {
		if err := jsonx.Unmarshal(params, &m); err != nil {
			return invalidParam("params", "params must be an object")
		}
	}
	sess := d.manager.GetSessionByID(pa.sessionID)
	for name, raw := range m {
		role, ok := roles[name]
		if !ok {
			return deny("an agent token cannot give " + name + " to " + verb)
		}
		if role == tokInert || tokenParamEmpty(raw) {
			continue
		}
		if role == tokRefused {
			return deny(name + " reaches past the session of the token")
		}
		var s string
		if err := jsonx.Unmarshal(raw, &s); err != nil {
			return invalidParam(name, name+" must be a string")
		}
		if sess == nil {
			return deny("the session of the token is gone")
		}
		switch role {
		case tokSession:
			if got, _ := d.manager.ResolveSession(s); got == nil || got.ID != sess.ID {
				return deny("session " + echoName(s) + " is not the session of the token")
			}
		case tokSessionID:
			if s != sess.ID {
				return deny(name + " names a session other than the session of the token")
			}
		case tokPane:
			if s == pa.window {
				continue
			}
			if _, err := findWindowStateIndex(sess.GetState().Windows, s); err != nil {
				return deny("pane " + echoName(s) + " is not in the session of the token")
			}
		}
	}
	return nil
}

func tokenParamEmpty(raw json.RawMessage) bool {
	switch string(bytes.TrimSpace(raw)) {
	case "", "null", "false", "0", `""`, "[]", "{}":
		return true
	}
	return false
}

func tokenSender(cs *connState) string {
	if cs == nil {
		return ""
	}
	ta := cs.tokenBound.Load()
	if ta == nil {
		return ""
	}
	return "token:" + ta.label
}
