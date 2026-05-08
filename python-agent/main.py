"""
Python LangGraph service — รับ task จาก Go MCP server แล้ว run agent
"""

from fastapi import FastAPI
from pydantic import BaseModel
from typing import Optional
import uvicorn

# LangGraph / LangChain imports
from langgraph.graph import StateGraph, END
from langchain_anthropic import ChatAnthropic
from langchain_core.messages import HumanMessage, AIMessage
from typing import TypedDict, List

app = FastAPI()

# ── Agent state ────────────────────────────────────────────────────────────

class AgentState(TypedDict):
    task: str
    context: str
    messages: List[dict]
    result: str
    steps: int

# ── LangGraph nodes ────────────────────────────────────────────────────────

llm = ChatAnthropic(model="claude-sonnet-4-20250514")

def plan_node(state: AgentState) -> AgentState:
    """วางแผนว่าจะทำอะไร"""
    response = llm.invoke([
        HumanMessage(content=f"Task: {state['task']}\nContext: {state['context']}\nวางแผนสั้นๆ")
    ])
    state["messages"].append({"role": "assistant", "content": response.content})
    state["steps"] += 1
    return state

def execute_node(state: AgentState) -> AgentState:
    """execute ตามแผน"""
    plan = state["messages"][-1]["content"]
    response = llm.invoke([
        HumanMessage(content=f"แผน: {plan}\nดำเนินการและสรุปผล")
    ])
    state["result"] = response.content
    state["steps"] += 1
    return state

def should_continue(state: AgentState) -> str:
    """ตัดสินใจว่าจะ loop ต่อหรือจบ"""
    if state["steps"] >= 3 or state["result"]:
        return "end"
    return "execute"

# ── Build graph ────────────────────────────────────────────────────────────

def build_graph():
    graph = StateGraph(AgentState)

    graph.add_node("plan", plan_node)
    graph.add_node("execute", execute_node)

    graph.set_entry_point("plan")
    graph.add_conditional_edges("plan", should_continue, {
        "execute": "execute",
        "end": END,
    })
    graph.add_edge("execute", END)

    return graph.compile()

agent = build_graph()

# ── FastAPI endpoint (called by Go) ────────────────────────────────────────

class RunRequest(BaseModel):
    task: str
    context: Optional[str] = ""

@app.post("/run")
async def run_agent(req: RunRequest):
    initial_state: AgentState = {
        "task": req.task,
        "context": req.context or "",
        "messages": [],
        "result": "",
        "steps": 0,
    }

    final_state = await agent.ainvoke(initial_state)

    return {
        "content": [
            {"type": "text", "text": final_state["result"]}
        ],
        "metadata": {
            "steps": final_state["steps"],
            "messages": len(final_state["messages"]),
        }
    }

if __name__ == "__main__":
    uvicorn.run(app, host="0.0.0.0", port=8000)
