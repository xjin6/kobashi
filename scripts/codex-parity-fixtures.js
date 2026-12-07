// Development-only oracle: the retained v2.4.3 JS supplies expected outputs.
// No Node runtime or JavaScript is included in the native application.
const catalog = require('../legacy/lib/codex-model-catalog');
const {resolveCodexServiceTier} = require('../legacy/lib/codex-service-tier');
const {retryCodexRequest} = require('../legacy/lib/codex-request-compat');
const cases = [];
const copy = value => JSON.parse(JSON.stringify(value));
function add(operation, args, run) {
  cases.push({operation, args: copy(args), expected: run(...args)});
}
function model(id) {
 return {id, name:id, vendor:'OpenAI', model_picker_enabled:true, supported_endpoints:['/responses'], capabilities:{type:'chat',supports:{streaming:true,tool_calls:true,vision:true,parallel_tool_calls:true,structured_outputs:true,reasoning_effort:['none','low','high','max']},limits:{max_context_window_tokens:1048576,max_prompt_tokens:1000000,max_output_tokens:32768}},kobashi_verified:{constraints:{},checkedAt:1}};
}
function native(id) {
 return {slug:id,display_name:'Native '+id,description:'Original description',supported_reasoning_levels:[{effort:'low',description:'Native low'},{effort:'ultra',description:'Native ultra'}],default_reasoning_level:'ultra',multi_agent_reasoning_effort:'max',multi_agent_version:'v2',shell_type:'unified_exec',visibility:'list',supported_in_api:true,priority:10,support_verbosity:true,truncation_policy:{mode:'tokens',limit:10000},experimental_supported_tools:[],base_instructions:'Native text\n',additional_speed_tiers:['fast'],service_tiers:[{id:'priority'}],default_service_tier:'priority',context_window:1000000};
}
for (const id of ['gpt-6-astra','gpt-5.6-sol','o3']) {
 const base = model(id), fast = model(id+'-fast');
 fast.vendor='Experimental';fast.name='Internal only';
 const pair = [base,fast];
 for (const models of [pair,[base],[fast],[...pair,{...model('gpt-private'),name:'Internal only'}]]) {
  add('select', [models], catalog.selectCopilotOpenAIModels);
  add('catalog', [{models:[native(id)]},models],catalog.buildKobashiModelCatalog);
 }
 for (const tier of [null,'auto','default','priority','fast','flex',false,{x:1}]) {
  const body = {model:id,service_tier:tier,input:[{role:'user',content:'preserve'}],tools:[{type:'function',name:'read'}],max_output_tokens:4096,reasoning:{effort:'max'},future:{preserve:true}};
  add('tier',[body,pair],(body,models)=>{const r=resolveCodexServiceTier(body,models);return {body:r.body,modelAlias:r.modelAlias,error:r.error}});
 }
 add('tier',[{model:id+'-fast',input:'direct'},pair],(body,models)=>{const r=resolveCodexServiceTier(body,models);return {body:r.body,modelAlias:r.modelAlias,error:r.error}});
 for (const field of ['reasoning_effort','vision','max_prompt_tokens','max_output_tokens','max_context_window_tokens']) {
  const limited = copy(fast);
  if(field==='reasoning_effort')limited.capabilities.supports[field]=['low'];
  else if(field==='vision')limited.capabilities.supports[field]=false;
  else limited.capabilities.limits[field]=123;
  add('catalog',[{models:[native(id)]},[base,limited]],catalog.buildKobashiModelCatalog);
  add('tier',[{model:id,service_tier:'priority',input:'preserve'},[base,limited]],(body,models)=>{const r=resolveCodexServiceTier(body,models);return {body:r.body,modelAlias:r.modelAlias,error:r.error}});
 }
 const shaped=native(id);delete shaped.base_instructions;shaped.model_messages={instructions_template:'Native template',other:'preserved'};
 add('catalog',[{models:[shaped]},pair],catalog.buildKobashiModelCatalog);
}
const ciphertext={model:'gpt-future',input:[{type:'agent_message',author:'/root/child',recipient:'/root',content:[{type:'input_text',text:'prefix'},{type:'encrypted_content',encrypted_content:'opaque'}]},{type:'reasoning',encrypted_content:'keep'},{role:'user',content:'keep'}]};
add('repair',[ciphertext,{error:{code:'invalid_request_body',message:'Encrypted function output content could not be decrypted or decoded.'}}],(body,error)=>{const r=retryCodexRequest(body,error);return {body:r.body,constraints:r.constraints}});
process.stdout.write(JSON.stringify(cases,null,2)+'\n');
