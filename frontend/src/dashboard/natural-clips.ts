// Fixed, public scripts. No customer data or arbitrary text is passed to the generator.
export const naturalClips = {
  welcome: {text:'Hello, and welcome to PaySplit! I will let you know when there is an important update. Your salary, your plan.',tone:'warm'},
  brief: {text:'You have a new notification from PaySplit.',tone:'neutral'},
  brief_batch: {text:'You have new notifications from PaySplit.',tone:'neutral'},
  salary: {text:'Good news! Your test salary has been received. Open PaySplit to see the details.',tone:'warm'},
  split_success: {text:'Your test salary split has been evaluated successfully. You can review the allocation details in PaySplit.',tone:'warm'},
  split_partial: {text:'Your test salary split is ready for review. Some allocations were unsuccessful. Please check the details.',tone:'careful'},
  split_failed: {text:'Your test salary split has been evaluated. No allocation succeeded. Please review the details.',tone:'careful'},
  allocation_skipped: {text:'One of your test salary allocations was skipped because funds were insufficient. Please review your split details.',tone:'careful'},
  allocation_failed: {text:'A test salary allocation was unsuccessful. Please review your split details.',tone:'careful'},
  batch_salary: {text:'Good news! A test salary was received. Open notifications to review the details.',tone:'warm'},
  batch_salary_split: {text:'Good news! A test salary was received, and a salary split has been evaluated. Open notifications to review the details.',tone:'warm'},
  batch_salary_problem: {text:'A test salary was received. Some allocations need your attention. Please review your notifications.',tone:'careful'},
  batch_split: {text:'A test salary split has been evaluated. Open notifications to review the details.',tone:'warm'},
  batch_problem: {text:'Some test salary allocations need your attention. Please review your notifications.',tone:'careful'},
  generic: {text:'You have a notification from PaySplit. Open the notification to read the details.',tone:'neutral'},
  // Exact text from local_notification_events (migration 00021). These clips
  // contain public templates only, never user-specific or financial data.
  notice_provider_salary: {text:'Synthetic salary received. A confirmed sandbox salary receipt was posted; review gross amount, fees and net balance.',tone:'warm'},
  notice_salary: {text:'Synthetic salary received. A local synthetic salary receipt was posted.',tone:'warm'},
  notice_split_success: {text:'Synthetic salary split evaluated. Salary split evaluation completed. Review the allocation details.',tone:'warm'},
  notice_split_partial: {text:'Synthetic salary split evaluated. Some allocations were unsuccessful. Review the split details.',tone:'careful'},
  notice_split_failed: {text:'Synthetic salary split evaluated. No allocation succeeded. Review the split details.',tone:'careful'},
  notice_allocation_skipped: {text:'Synthetic allocation unsuccessful. An allocation was skipped due to insufficient funds.',tone:'careful'},
  notice_allocation_failed: {text:'Synthetic allocation unsuccessful. An allocation failed. Review the split details.',tone:'careful'},
  notice_test: {text:'This is a PaySplit voice test. Your natural notification announcer is ready.',tone:'warm'},
} as const
export type NaturalClip = keyof typeof naturalClips
export function clipLine(id:NaturalClip){return {...naturalClips[id],clip:id}}
export function naturalClipURL(id:unknown, page:string):string|null {
  if(typeof id!=='string'||!Object.prototype.hasOwnProperty.call(naturalClips,id))return null
  const url=new URL(`voice/natural-v1/${id}.wav?v=pcm16`,page)
  if(!['http:','https:'].includes(url.protocol)||url.origin!==new URL(page).origin)return null
  return url.href
}
