# System design: tenant inquiry bot (draft)

Updated 2026-12-16: tenant lookup by phone number in the existing tenant records, outbox pattern (inquiry write and queue send in one Postgres transaction), verifier retry, inquiry updates published to a queue.

## System design

```mermaid
flowchart TB
    tenant([Tenant])
    pm([Property Manager])
    vendor([Vendor])
    llm[[LLM provider, EU-hosted]]

    subgraph CH[Tenant channels]
        msgr[Telegram / WhatsApp]
    end

    subgraph MP[Message Platform]
        gw[message-gateway<br/>webhooks in, sends out]
    end

    subgraph PG[PostgreSQL: inquiry writes and queue sends share one transaction]
        idb[(inquiries and messages)]
        qin[(PGMQ: inbound)]
        qout[(PGMQ: outbound)]
        qev[(PGMQ: inquiry-events)]
        qal[(PGMQ: manager-alerts)]
    end

    subgraph AP[Agentic Platform]
        orch[orchestrator]
        subgraph AG[agents]
            ha[historic-agent]
            ca[categorizer-agent]
            ma[main-agent]
            rv[response-verifier-agent<br/>retry once, then hand over]
        end
        te[tool-engine<br/>injects tenant id, checks access]
        itool[inquiries-tool]
        wt[workflow-tool]
    end

    subgraph INQ[Inquiry system]
        api[inquiry API]
        inbox[manager inbox, React]
        notif[email-notifier]
    end

    subgraph EX[Existing platform]
        tr[tenant records]
    end

    tenant <--> msgr
    msgr <--> gw
    gw -- find tenant by phone number --> tr
    gw -- tenant id + message --> qin
    qin --> orch
    orch --> AG
    AG --> llm
    orch --> te
    te --> itool
    te --> wt
    itool --> api
    wt --> api
    api -- inquiry + outbox write --> idb
    api --> qout
    api --> qev
    api --> qal
    qout --> gw
    qev -- inquiry updated --> orch
    qal --> notif
    notif --> pm
    pm --> inbox
    inbox --> api
    pm -. phone or email, automate in phase 2 .-> vendor
```

## Full flow: leaky tap, from first message to vendor booked

```mermaid
sequenceDiagram
	autonumber
	actor tenant1
	participant messenger as messenger app
	box DimGray Message Platform
	participant m-gw as message-gateway
	end
	box SaddleBrown PGMQ queues (PostgreSQL)
	participant q-in@{ "type" : "queue" } as inbound
	participant q-out@{ "type" : "queue" } as outbound
	participant q-ev@{ "type" : "queue" } as inquiry-events
	participant q-al@{ "type" : "queue" } as manager-alerts
	end
	box DarkSlateGray Agentic Platform
	participant orch as orchestrator
	participant c-a as categorizer-agent
	participant h-a as historic-agent
	participant m-a as main-agent
	participant rv-a as response-verifier-agent
	participant te as tool-engine
	participant i-t as inquiries-tool
	participant w-t as workflow-tool
	end
	box LightSlateGray inquiry system
	participant inq as inquiry system
	%% this should be more sophisticated to allow emergency notifications through pager %%
	participant e-ts as email-notifier
	end
	box DarkOliveGreen existing platform
	participant tr as tenant records
	end
	actor pm as Property Manager
	actor vendor

	%% ---------- message 1: new repair inquiry ----------
	tenant1 ->> messenger: Hello I have a leaky tap
	messenger -) m-gw: message1 from tenant1's phone number

	rect
	m-gw ->>+ tr: find tenant by phone number
	tr -->>- m-gw: tenant1
	m-gw -) q-in: tenant1, message1
	end

	q-in ->> orch: tenant1, message1 (hidden from other readers until archived)

	rect
	orch ->>+ te: load the last N inquiries of tenant1
	te ->>+ i-t: load the last N inquiries of tenant1
	i-t ->>+ inq: load the last N inquiries of tenant1
	inq -->>- i-t: last N inquiries of tenant1
	i-t -->>- te: last N inquiries of tenant1
	te -->>- orch: last N inquiries of tenant1
	end

	rect
	orch ->> h-a: message1, last N inquiries of tenant1
	h-a -->> orch: it doesn't belong to any inquiry
	end

	rect
	orch ->> c-a: message1
	c-a -->> orch: category: damage and repairs
	end

	rect
	orch ->>+ te: create new inquiry: tenant1, message1, category: damage and repairs
	te ->>+ i-t: create new inquiry
	i-t ->>+ inq: create new inquiry
	inq -->>- i-t: inquiry1
	i-t -->>- te: inquiry1
	te -->>- orch: inquiry1
	end

	rect
	orch ->> m-a: tenant1, message1, category, inquiry1
	m-a -->> orch: response1 (Hello! Which taps are leaking?)
	orch ->> rv-a: tenant1, message1, category, response1
	alt verifier approves
		rv-a -->> orch: ok
	else verifier rejects: retry once with the reason
		rv-a -->> orch: rejected, reason
		orch ->> m-a: tenant1, message1, category, inquiry1, rejection reason
		m-a -->> orch: response1 (revised)
		orch ->> rv-a: tenant1, message1, category, response1 (revised)
		rv-a -->> orch: ok
	else verifier rejects again: hand over to the manager
		rv-a -->> orch: rejected, reason
		Note over orch,inq: notify manager through workflow-tool (same flow as message 3).<br/>response1 becomes a holding reply: "A manager will get back to you shortly."
	end
	end

	rect
	orch ->>+ te: save response1 to inquiry1
	te ->>+ i-t: save response1 to inquiry1
	i-t ->>+ inq: save response1 to inquiry1
	Note over q-out,inq: outbox: ONE transaction appends response1 to inquiry1 and enqueues it
	inq -) q-out: tenant1, inquiry1, response1
	inq -->>- i-t: saved
	i-t -->>- te: saved
	te -->>- orch: saved
	orch ->> q-in: archive message1
	end

	rect
	q-out ->> m-gw: tenant1, inquiry1, response1
	m-gw -) messenger: response1 to tenant1
	m-gw ->> q-out: archive response1
	end
	messenger -) tenant1: response1

	%% ---------- message 2: follow-up on the same inquiry ----------
	tenant1 ->> messenger: Only the kitchen tap is leaking
	messenger -) m-gw: message2 from tenant1's phone number

	rect
	m-gw ->>+ tr: find tenant by phone number
	tr -->>- m-gw: tenant1
	m-gw -) q-in: tenant1, message2
	end

	q-in ->> orch: tenant1, message2

	rect
	orch ->>+ te: load the last N inquiries of tenant1
	te ->>+ i-t: load the last N inquiries of tenant1
	i-t ->>+ inq: load the last N inquiries of tenant1
	inq -->>- i-t: last N inquiries of tenant1
	i-t -->>- te: last N inquiries of tenant1
	te -->>- orch: last N inquiries of tenant1
	end

	rect
	orch ->> h-a: message2, last N inquiries of tenant1
	h-a -->> orch: inquiry1
	Note over orch,h-a: category comes from inquiry1, so the categorizer is skipped
	end

	rect
	orch ->> m-a: tenant1, message2, category, inquiry1
	m-a -->> orch: response2 (Okay. Thank you! Can you send a few photos of the leaking tap to forward to the repairman?)
	orch ->> rv-a: tenant1, message2, category, response2
	rv-a -->> orch: ok
	end

	rect
	orch ->>+ te: save message2 and response2 to inquiry1
	te ->>+ i-t: save message2 and response2 to inquiry1
	i-t ->>+ inq: save message2 and response2 to inquiry1
	Note over q-out,inq: outbox: one transaction
	inq -) q-out: tenant1, inquiry1, response2
	inq -->>- i-t: saved
	i-t -->>- te: saved
	te -->>- orch: saved
	orch ->> q-in: archive message2
	end

	rect
	q-out ->> m-gw: tenant1, inquiry1, response2
	m-gw -) messenger: response2 to tenant1
	m-gw ->> q-out: archive response2
	end
	messenger -) tenant1: response2

	%% ---------- message 3: photos, hand over to the manager ----------
	tenant1 ->> messenger: Sure! [Photo1], [Photo2]
	messenger -) m-gw: message3 from tenant1's phone number

	rect
	m-gw ->>+ tr: find tenant by phone number
	tr -->>- m-gw: tenant1
	m-gw -) q-in: tenant1, message3
	end

	q-in ->> orch: tenant1, message3

	rect
	orch ->>+ te: load the last N inquiries of tenant1
	te ->>+ i-t: load the last N inquiries of tenant1
	i-t ->>+ inq: load the last N inquiries of tenant1
	inq -->>- i-t: last N inquiries of tenant1
	i-t -->>- te: last N inquiries of tenant1
	te -->>- orch: last N inquiries of tenant1
	end

	rect
	orch ->> h-a: message3, last N inquiries of tenant1
	h-a -->> orch: inquiry1
	end

	rect
	orch ->> m-a: tenant1, message3, category, inquiry1
	m-a -->> orch: response3 (Thanks! Involving Property Manager), workflow_tool(notify manager)
	orch ->> rv-a: tenant1, message3, category, response3, workflow_tool(notify manager)
	rv-a -->> orch: ok
	end

	Note over orch: notify the manager first, then reply,<br/>so the tenant only hears "manager involved" once that is recorded

	rect
	orch ->>+ te: notify manager inquiry1
	te ->>+ w-t: notify manager inquiry1
	w-t ->>+ inq: notify manager inquiry1
	Note over q-al,inq: outbox: one transaction sets inquiry1 to "needs manager" and enqueues the alert
	inq -) q-al: inquiry1 requires attention
	inq -->>- w-t: done
	w-t -->>- te: done
	te -->>- orch: done
	end

	rect
	orch ->>+ te: save message3 and response3 to inquiry1
	te ->>+ i-t: save message3 and response3 to inquiry1
	i-t ->>+ inq: save message3 and response3 to inquiry1
	Note over q-out,inq: outbox: one transaction
	inq -) q-out: tenant1, inquiry1, response3
	inq -->>- i-t: saved
	i-t -->>- te: saved
	te -->>- orch: saved
	orch ->> q-in: archive message3
	end

	par reply to tenant
		q-out ->> m-gw: tenant1, inquiry1, response3
		m-gw -) messenger: response3 to tenant1
		m-gw ->> q-out: archive response3
		messenger -) tenant1: response3
	and alert manager
		q-al ->> e-ts: inquiry1 requires attention
		e-ts ->> pm: inquiry1 requires attention
		e-ts ->> q-al: archive alert
	end

	%% ---------- manager books the vendor, tenant is told automatically ----------
	rect
	pm ->> vendor: fix tenant1 tap
	vendor -->> pm: tomorrow 15:00
	pm ->> inq: update inquiry1: vendor scheduled tomorrow 15:00
	Note over q-ev,inq: outbox: one transaction updates inquiry1 and enqueues the event
	inq -) q-ev: inquiry1 updated: vendor scheduled tomorrow 15:00
	end

	rect
	q-ev ->> orch: inquiry1 updated: vendor scheduled tomorrow 15:00
	orch ->> m-a: tenant1, inquiry1, update
	m-a -->> orch: response4 (The plumber is coming tomorrow at 15:00)
	orch ->> rv-a: tenant1, inquiry1, update, response4
	rv-a -->> orch: ok
	end

	rect
	orch ->>+ te: save response4 to inquiry1
	te ->>+ i-t: save response4 to inquiry1
	i-t ->>+ inq: save response4 to inquiry1
	Note over q-out,inq: outbox: one transaction
	inq -) q-out: tenant1, inquiry1, response4
	inq -->>- i-t: saved
	i-t -->>- te: saved
	te -->>- orch: saved
	orch ->> q-ev: archive event
	end

	rect
	q-out ->> m-gw: tenant1, inquiry1, response4
	m-gw -) messenger: response4 to tenant1
	m-gw ->> q-out: archive response4
	end
	messenger -) tenant1: response4
```




