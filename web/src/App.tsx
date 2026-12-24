import { BrowserRouter, Routes, Route } from "react-router";
import HomePage from "./HomePage";
import WorkflowEditor from "./WorkflowEditor";

export default function App() {
  return(
   <BrowserRouter>
     <Routes>
       <Route path="/" element={<HomePage/>}></Route>
       <Route path="/workflows/:id" element={<WorkflowEditor/>}></Route>
     </Routes>
   </BrowserRouter>
  );
}

