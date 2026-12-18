---
type: note
created: 2026-12-15
tags: []
---
requirements for the MVP:
- tenants can write their inquiries to Telegram
- the bot greets them understands the inquiry, asks for necessary context and responds to tenants
- for each message the bot has to:
	- understand the inquiry type
	- check if this message belongs in previously created inquiry for that tenant and if yes load that context
	- load the necessary skill for the given inquiry type
	- understand what's needed next
	- optionally call a tool (lookup tool - what's the current status, trigger workflow - involve Property Manager)
	- draft a response
	- review the response and send it to tenant
- ticketing system for Property Manager
	- shows ongoing and past tickets
	- shows anything that requires immediate attention on top
	- clicking one of the tickets shows you the chat history, any notes by Property Manager about this ticket and the ticket's status
- tool engine
	- proper secure flows so each tool call belongs to the specific tenant and Property manager and AI cannot modify tenant id or property manager id for tool calls
	- lookup tool for current ticket status
	- trigger workflow tool to involve Property Manager


```mermaid
sequenceDiagram
	autonumber
	actor tenant1
	participant messenger as messenger app
	box DimGray Message Platform
	participant m-gw as message-gateway
	participant mq@{ "type" : "queue" } as PGMQ
	end 
	box DarkSlateGray Agentic Platform
	participant orch as orchestrator
	participant c-a as categorizer-agent
	participant h-a as historic-agent
	participant m-a as main-agent
	participant rv-a as response-verifier-agent
	participant te as tool-engine
	participant t-t as tickets-tool
	participant w-t as workflow-tool
	end
	box LightSlateGray ticketing system
	participant ts as ticketing system
	%% this should be more sophisticated to allow emergency notifications through pager %%
	participant e-ts as email-notifier
	end
	actor pm as Property Manager
	actor vendor
	
	tenant1 ->> messenger: Hello I have a leaky tap
	messenger -) m-gw: message1 from tenant1
	m-gw -) mq: message1 from tenant1
	mq ->> orch: message1 from tenant1
	
	rect
	orch ->>+ te: load the last N tickets of tenant1
	activate orch
	te ->>+ t-t: load the last N tickets of tenant1
	t-t ->>+ ts: load the last N tickets of tenant1
	ts -->>- t-t: last N tickets of tenant1
	t-t -->>- te: last N tickets of tenant1
	te -->>- orch: last N tickets of tenant1
	deactivate orch
	end
	
	rect
	orch ->> h-a: message1, last N tickets of tenant1
	h-a -->> orch: it doesn't belong to any ticket
	end
	
	rect
	orch ->> c-a: message1
	c-a -->> orch: category: damage and repairs
	end
	
	rect
	orch ->>+ te: create new ticket: tenant1, message1, category: damage and repairs
	activate orch
	te ->>+ t-t: create new ticket
	t-t ->>+ ts: create new ticket
	ts -->>- t-t: ticket1
	t-t -->>- te: ticket1
	te -->>- orch: ticket1
	deactivate orch
	end
	
	rect
	orch ->> m-a: tenant1, message1, category, ticket1
	m-a -->> orch: ticket1, response1 (Hello! Which taps are leaking?)
	orch ->> rv-a: tenant1, message1, category, response1
	rv-a -->> orch: ok
	end
	
	par send message
	orch -) mq: tenant1, ticket1, message1, response1
	mq ->> m-gw: tenant1, ticket1, message1, response1
	m-gw -) messenger: tenant1, ticket1, message1, response1
	and update ticket
	orch ->> te: update ticket ticket1, response1
	te ->> t-t: update ticket ticket1, response1
	t-t ->> ts: update ticket ticket1, response1
	end
	
	messenger -) tenant1: response1, ticket1
	
	tenant1 ->> messenger: Only the kitchen tap is leaking
	messenger -) m-gw: message2 from tenant1
	m-gw -) mq: message2 from tenant1
	mq ->> orch: message2 from tenant1
	
	rect
	orch ->>+ te: load the last N tickets of tenant1
	activate orch
	te ->>+ t-t: load the last N tickets of tenant1
	t-t ->>+ ts: load the last N tickets of tenant1
	ts -->>- t-t: last N tickets of tenant1
	t-t -->>- te: last N tickets of tenant1
	te -->>- orch: last N tickets of tenant1
	deactivate orch
	end
	
	rect
	orch ->> h-a: message2, last N tickets of tenant1
	h-a -->> orch: ticket1
	end
	
	rect
	orch ->> m-a: tenant1, message2, category, ticket1
	m-a -->> orch: ticket1, response2 (Okay. Thank you! Can you send a few photos of the leaking tap to forward to repairman?)
	orch ->> rv-a: tenant1, message2, category, response2
	rv-a -->> orch: ok
	end
	
	par send message
	orch -) mq: tenant1, ticket1, message2, response2
	mq ->> m-gw: tenant1, ticket1, message2, response2
	m-gw -) messenger: tenant1, ticket1, message2, response2
	and update ticket
	orch ->> te: update ticket ticket1, response2
	te ->> t-t: update ticket ticket1, response2
	t-t ->> ts: update ticket ticket1, response2
	end
	
	messenger -) tenant1: response2, ticket1
	
	tenant1 ->> messenger: Sure! [Photo1], [Photo2]
	messenger -) m-gw: message3 from tenant1
	m-gw -) mq: message3 from tenant1
	mq ->> orch: message3 from tenant1
	
	rect
	orch ->>+ te: load the last N tickets of tenant1
	activate orch
	te ->>+ t-t: load the last N tickets of tenant1
	t-t ->>+ ts: load the last N tickets of tenant1
	ts -->>- t-t: last N tickets of tenant1
	t-t -->>- te: last N tickets of tenant1
	te -->>- orch: last N tickets of tenant1
	deactivate orch
	end
	
	rect
	orch ->> h-a: message3, last N tickets of tenant1
	h-a -->> orch: ticket1
	end
	
	rect
	orch ->> m-a: tenant1, message3, category, ticket1
	m-a -->> orch: ticket1, response3 (Thanks! Involving Property Manager), workflow_tool(notify manager)
	orch ->> rv-a: tenant1, message3, category, response3, workflow_tool(notify manager)
	rv-a -->> orch: ok
	end
	
	par send message
	orch -) mq: tenant1, ticket1, message3, response3
	mq ->> m-gw: tenant1, ticket1, message3, response3
	m-gw -) messenger: tenant1, ticket1, message3, response3
	and update ticket
	orch ->> te: update ticket ticket1, response3
	te ->> t-t: update ticket ticket1, response3
	t-t ->> ts: update ticket ticket1, response3
	and notify manager
	orch ->> te: notify manager ticket1
	te ->> w-t: notify manager ticket1
	w-t ->> ts: notify manager ticket1
	ts ->> e-ts: notify manager ticket1
	e-ts ->> pm: ticket1 requires attention
	end
	
	rect
	pm ->> vendor: fix tenant1 tap
	vendor -->> pm: tomorrow 15:00
	pm ->> ts: update ticket1, scheduled vendor tomorrow 15:00
	ts ->> orch: tenant1 scheduled vendor tomorrow 15:00
	orch -) mq: tenant1 scheduled vendor tomorrow 15:00
	mq ->> m-gw: tenant1 scheduled vendor tomorrow 15:00
	m-gw -) messenger: tenant1 scheduled vendor tomorrow 15:00
	messenger -) tenant1: scheduled vendor tomorrow 15:00
	end
```

