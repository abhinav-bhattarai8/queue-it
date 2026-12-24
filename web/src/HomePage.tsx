import {useState} from "react";
import { useNavigate } from "react-router";

type Workflow = {
    id: number;
    name: string;
    is_active: boolean;
};

export default function HomePage() {

    const navigate = useNavigate()
    const [workflows, setWorkflows] = useState<Workflow[]>([])
    const [name, setName] = useState("")

    const handleCreate = () => {
        const trimmed = name.trim();
        if (!trimmed) return;

        const newId = Date.now();

        setWorkflows( (prev) => [...prev, {
            id: newId,
            name: trimmed,
            is_active: true
        }]);
        setName("")

        navigate(`/workflows/${newId}`)
    };

    return(
        <div>
            <div>
                <h1>Workflows</h1>
                <input
                   type="text"
                   value={name}
                   onChange={(e) => setName(e.target.value)}
                   placeholder="Workflow name" 
                />
                <button onClick={handleCreate}>New Workflow</button>
            </div>

            <ul>
                {workflows.map((wf) => (
                    <li key = {wf.id}
                        onClick = { () => navigate(`/workflows/${wf.id}`)}
                    >
                        <strong>{wf.name}</strong> - {wf.is_active ? "Active" : "Inactive"}

                    </li>
                ))}
            </ul>
        </div>
    )

}