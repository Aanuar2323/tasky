// Run from this directory-independent fixture; imports Tasky's legacy modules and uses only synthetic data.
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
const temp=await fs.mkdtemp(path.join(os.tmpdir(),'tasky-contract-'));
process.env.STORAGE_ROOT=temp; for(const name of ['OPENROUTER_API_KEY','NVIDIA_API_KEY','MODEL','OPENROUTER_MODEL','NVIDIA_MODEL']) delete process.env[name];
const original=await import('../../../../api/src/llm/providers.js');
const caps=await import('../../../../api/src/llm/capabilities.js');
const capture=()=>({providers:original.getAvailableProviders(),activeProvider:original.getActiveProviderId()});
try {
 const start=capture();
 await original.updateProviderConfig({provider:'nvidia',apiKey:'synthetic-nvidia',model:'openai/gpt-oss-120b'}); const afterKey=capture();
 await original.updateProviderConfig({provider:'openrouter',apiKey:'synthetic-openrouter',model:'synthetic/model:free'}); const afterSecond=capture();
 original.setActiveProvider('openrouter');const switched=capture();
 const catalog=[{id:'synthetic/model:free',name:'Synthetic',context_length:64000,supported_parameters:['tools','reasoning'],top_provider:{max_completion_tokens:4000},architecture:{input_modalities:['image']},pricing:{prompt:'0',completion:'0'}}];
 const models=await caps.listModels('openrouter',{fetchImpl:async()=>Response.json({data:catalog})});
 const p=await caps.getModelProfile('openrouter','synthetic/model:free'); const {contextLength,maxOutput,tools,vision,reasoning,reasoningLevels,defaultReasoningLevel}=p;
 await caps.learnCapability('openrouter','synthetic/model:free',{tools:false,temperature:false,maxOutput:1500}); const learned=await caps.getModelProfile('openrouter','synthetic/model:free'); const learnedCapabilities={contextLength:learned.contextLength,maxOutput:learned.maxOutput,tools:learned.tools,vision:learned.vision,reasoning:learned.reasoning,reasoningLevels:learned.reasoningLevels,defaultReasoningLevel:learned.defaultReasoningLevel};
 console.log('FIXTURE:'+JSON.stringify({start,afterKey,afterSecond,switched,models,capabilities:{contextLength,maxOutput,tools,vision,reasoning,reasoningLevels,defaultReasoningLevel},learnedCapabilities}));
 await new Promise(r=>setTimeout(r,40));
} finally {await fs.rm(temp,{recursive:true,force:true})}
