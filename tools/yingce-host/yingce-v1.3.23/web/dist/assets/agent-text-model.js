import {D as normalizeModelOption,g as selectableModels,y as decodeModel} from './use-config-store-BNvhZKBV.js';

export function agentTextSelection(config,savedModel){
  const channels=config.channels.filter(channel=>channel.enabled!==false);
  const availableConfig={...config,channels};
  const options=selectableModels(availableConfig,'text');
  const resolve=value=>{
    if(typeof value!=='string'||!value.trim())return '';
    const key=value.trim();
    if(decodeModel(key)){
      const canonical=normalizeModelOption(key,channels);
      return options.includes(canonical)?canonical:'';
    }
    const matches=options.filter(option=>{
      const {channelId,model}=decodeModel(option);
      const channel=channels.find(channel=>channel.id===channelId);
      return model===key||channel.modelAliases?.[key]===model;
    });
    return matches.length===1?matches[0]:'';
  };
  const model=[savedModel,config.chapterTextModel,config.textModel].map(resolve).find(Boolean)||(options.length===1?options[0]:'');
  return {config:availableConfig,options,model};
}

export async function agentTextRequestConfig({config,model:selected},loadProtocols){
  if(!selected)throw Error('请选择当前渠道中可用的文字模型');
  const {channelId,model}=decodeModel(selected);
  const channel=config.channels.find(channel=>channel.id===channelId);
  const cost=channel.modelCosts?.find(item=>item.model===model);
  const request={...config,model:selected,textModel:selected,taskWorkflowProvider:'model'};
  if(channel.scope==='system'||cost?.logicalModelId||cost?.protocol||channel.interfaceType)return request;

  // Match the text test's default for an OpenAI-compatible channel with no saved protocol.
  const missing=()=>Error('所选文字模型没有可用协议，请在模型设置中为该模型保存文本协议');
  if(channel.apiFormat!=='openai')throw missing();
  if(!channel.baseUrl?.trim()||!channel.apiKey?.trim())throw Error('请先在模型设置中保存所选渠道的 Base URL 和 API Key');
  const protocols=(await loadProtocols()).filter(item=>item.enabled&&!item.unavailableReason&&item.categories?.[0]==='text');
  const protocol=['chat-completion','openai-response'].find(id=>protocols.some(item=>item.id===id))||protocols[0]?.id;
  if(!protocol)throw missing();
  const modelCosts=[...(channel.modelCosts||[]).filter(item=>item.model!==model),{...cost,model,capability:'text',protocol}];
  return {...request,channels:config.channels.map(item=>item===channel?{...channel,modelCosts}:item)};
}
