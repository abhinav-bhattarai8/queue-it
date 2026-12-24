import { useParams, Link } from "react-router";
import {useNodesState, type Node, type Edge, addEdge, type Connection, useEdgesState, ReactFlow, Background, Controls} from "@xyflow/react";
import { useCallback } from "react";
import "@xyflow/react/dist/style.css";

const initialNodes: Node[] = [
    { id: "1", position: { x: 100, y: 150 }, data: { label: "Trigger: Webhook" } },
    { id: "2", position: { x: 400, y: 150 }, data: { label: "Action: HTTP Request" } },
];

const initialEdges: Edge[] = [
    { id: "e1-2", source: "1", target: "2" },
];

export default function WorkflowEditor() {
    const {id} = useParams();
    const [nodes, ,onNodesChange] = useNodesState(initialNodes);
    const [edges, setEdges, onEdgesChange] = useEdgesState(initialEdges);

    const onConnect = useCallback(
        (connection: Connection) => setEdges((eds) => addEdge(connection, eds)),
        [setEdges]
    );

    return(
        <div style={{ width: "100vw", height: "100vh", display: "flex", flexDirection: "column" }}>
            <header>
                <Link to="/">Back</Link>
                <span>
                    Editing Workflow #{id}
                </span>
            </header>

            <div style={{ flex: 1 }}>
                <ReactFlow
                    nodes= {nodes}
                    edges= {edges}
                    onNodesChange={onNodesChange}
                    onEdgesChange={onEdgesChange}
                    onConnect={onConnect}
                    fitView
                >
                    <Background/>
                    <Controls/>
                </ReactFlow>
            </div>
        </div>
    );
}