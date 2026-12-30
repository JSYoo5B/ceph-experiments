RGWDebugLog("tc operation " .. Request.RGWOp)
if Request.CopyFrom then
  RGWDebugLog("tc copied from " .. Request.CopyFrom.Object.Name)
end
